package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/abhi-vmlinuz/nexus-framework/nexus-installer/internal"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"strings"
)

type logMsg string

type logWriter struct {
	program *tea.Program
}

func (lw logWriter) Write(p []byte) (n int, err error) {
	s := internal.StripANSI(string(p))
	lines := strings.Split(s, "\n")
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			lw.program.Send(logMsg(line))
		}
	}
	return len(p), nil
}

// detectRepoRoot finds the source checkout the installer runs from.
// It honours NEXUS_REPO_ROOT, then walks up from the working directory
// looking for nexus-engine. Returns "" when no checkout is found, so the
// caller can fail with a clear message instead of building in /nexus-engine.
func detectRepoRoot() string {
	if p := os.Getenv("NEXUS_REPO_ROOT"); p != "" {
		return p
	}
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for i := 0; i < 4; i++ {
		if _, err := os.Stat(filepath.Join(dir, "nexus-engine")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func main() {
	m := NewModel()

	// Headless mode: the TUI needs a real terminal, which SSH-driven nodes
	// do not have. Every phase is the same code path, just without the UI.
	nonInteractive := flag.Bool("non-interactive", false, "run every phase without the TUI")
	mode := flag.String("mode", "", "dev or prod (default dev)")
	redis := flag.String("redis", "", "nerdctl or host (default nerdctl)")
	registry := flag.String("registry", "", "local, dockerhub, ghcr, ecr or custom (default local)")
	registryURL := flag.String("registry-url", "", "registry URL (custom/ecr)")
	registryUser := flag.String("registry-user", "", "registry username")
	registryPass := flag.String("registry-pass", "", "registry password or token")
	enginePort := flag.String("engine-port", "", "engine port (default 8081)")
	agentPort := flag.String("agent-port", "", "node agent port (default 50051)")
	flag.Parse()

	if *mode != "" {
		m.Mode = *mode
	}
	if *redis != "" {
		m.RedisBackend = *redis
	}
	if *registry != "" {
		m.RegistryType = *registry
	}
	if *registryURL != "" {
		m.RegistryURL = *registryURL
	}
	if *registryUser != "" {
		m.RegistryUser = *registryUser
	}
	if *registryPass != "" {
		m.RegistryPass = *registryPass
	}
	if *enginePort != "" {
		m.EnginePort = *enginePort
	}
	if *agentPort != "" {
		m.AgentPort = *agentPort
	}

	if *nonInteractive {
		if err := runHeadless(m); err != nil {
			fmt.Fprintf(os.Stderr, "\nInstallation failed: %v\n", err)
			os.Exit(1)
		}
		return
	}

	p := tea.NewProgram(m, tea.WithAltScreen())
	internal.GlobalOutputWriter = logWriter{program: p}

	finalModel, err := p.Run()
	if err != nil {
		fmt.Printf("Alas, there's been an error: %v\n", err)
		os.Exit(1)
	}

	if m, ok := finalModel.(Model); ok {
		if m.CurrentPage != PageComplete {
			if m.InstallError != nil {
				fmt.Fprintf(os.Stderr, "\nInstallation failed: %v\n", m.InstallError)
			} else {
				fmt.Fprintln(os.Stderr, "\nInstallation cancelled.")
			}
			os.Exit(1)
		}
	}
}

func (m Model) Init() tea.Cmd {
	return m.Spinner.Tick
}

// runHeadless executes every installation phase without the TUI, for
// headless nodes: `nexus-installer --non-interactive [--mode prod ...]`.
func runHeadless(m Model) error {
	if m.Mode != "dev" && m.Mode != "prod" {
		return fmt.Errorf("invalid --mode %q (dev or prod)", m.Mode)
	}
	if m.RedisBackend != "nerdctl" && m.RedisBackend != "host" {
		return fmt.Errorf("invalid --redis %q (nerdctl or host)", m.RedisBackend)
	}
	switch m.RegistryType {
	case "local", "dockerhub", "ghcr", "ecr", "custom":
	default:
		return fmt.Errorf("invalid --registry %q", m.RegistryType)
	}
	fmt.Printf("Nexus installer (non-interactive): mode=%s redis=%s registry=%s engine-port=%s\\n",
		m.Mode, m.RedisBackend, m.RegistryType, m.EnginePort)
	for step := 0; ; step++ {
		msg := m.runInstallation(step)()
		switch v := msg.(type) {
		case taskProgressMsg:
			if log := strings.TrimSpace(v.log); log != "" {
				fmt.Printf("%s\\n%s\\n", v.task, log)
			} else {
				fmt.Println(v.task)
			}
		case installErrorMsg:
			return v.err
		case installCompleteMsg:
			fmt.Println("Installation complete.")
			return nil
		}
	}
}

type installErrorMsg struct{ err error }
type installCompleteMsg struct{}
type taskProgressMsg struct {
	task     string
	progress float64
	step     int
	log      string
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case logMsg:
		m.Logs = append(m.Logs, "> "+string(msg))
		if len(m.Logs) > 10 {
			m.Logs = m.Logs[len(m.Logs)-10:]
		}
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.Spinner, cmd = m.Spinner.Update(msg)
		return m, cmd

	case taskProgressMsg:
		m.CurrentTask = msg.task
		m.Progress = msg.progress
		return m, m.runInstallation(msg.step)

	case installErrorMsg:
		m.InstallError = msg.err
		m.Installing = false
		return m, nil

	case installCompleteMsg:
		m.Installing = false
		m.CurrentPage = PageComplete
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			m.Quitting = true
			return m, tea.Quit

		case "up", "k":
			if m.Cursor > 0 {
				m.Cursor--
			}
		case "down", "j":
			// Max cursor depends on page
			max := 0
			switch m.CurrentPage {
			case PageMode:
				max = 1
			case PageRedis:
				max = 1
			case PageRegistry:
				max = 4
			}
			if m.Cursor < max {
				m.Cursor++
			}

		case "enter":
			return m.handleNext()

		case "tab":
			if len(m.Inputs) > 0 {
				m.Focused = (m.Focused + 1) % len(m.Inputs)
				for i := range m.Inputs {
					if i == m.Focused {
						m.Inputs[i].Focus()
					} else {
						m.Inputs[i].Blur()
					}
				}
			}
		}
	}

	// Update text inputs if any are focused
	if len(m.Inputs) > 0 {
		var cmd tea.Cmd
		m.Inputs[m.Focused], cmd = m.Inputs[m.Focused].Update(msg)
		return m, cmd
	}

	return m, nil
}

func (m Model) handleNext() (Model, tea.Cmd) {
	switch m.CurrentPage {
	case PageWelcome:
		m.CurrentPage = PageMode
		m.Cursor = 0
	case PageMode:
		if m.Cursor == 0 {
			m.Mode = "dev"
		} else {
			m.Mode = "prod"
		}
		m.CurrentPage = PageRedis
		m.Cursor = 0
	case PageRedis:
		if m.Cursor == 0 {
			m.RedisBackend = "nerdctl"
		} else {
			m.RedisBackend = "host"
		}
		m.CurrentPage = PageRegistry
		m.Cursor = 0
	case PageRegistry:
		types := []string{"local", "dockerhub", "ghcr", "ecr", "custom"}
		m.RegistryType = types[m.Cursor]
		if m.RegistryType == "local" {
			m.setupPortInputs()
			m.CurrentPage = PagePorts
		} else {
			m.setupCredentialInputs()
			m.CurrentPage = PageCredentials
		}
	case PageCredentials:
		m.RegistryUser = m.Inputs[0].Value()
		m.RegistryPass = m.Inputs[1].Value()
		m.setupPortInputs()
		m.CurrentPage = PagePorts
	case PagePorts:
		m.EnginePort = m.Inputs[0].Value()
		m.AgentPort = m.Inputs[1].Value()
		m.CurrentPage = PageSummary
	case PageSummary:
		m.CurrentPage = PageInstalling
		m.Installing = true
		m.CurrentTask = "Phase 0/12: Initializing environment..."

		return m, tea.Batch(
			m.Spinner.Tick,
			m.runInstallation(0),
		)
	case PageInstalling:
		if m.InstallError != nil {
			return m, tea.Quit
		}
	case PageComplete:
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) runInstallation(step int) tea.Cmd {
	return func() tea.Msg {
		user := os.Getenv("USER")
		home, _ := os.UserHomeDir()
		if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" {
			user = sudoUser
			// If we are under sudo, os.UserHomeDir() might return /root.
			// Try to get the real user's home.
			if out, err := internal.RunCommand(fmt.Sprintf("getent passwd %s | cut -d: -f6", user)); err == nil {
				home = strings.TrimSpace(out)
			}
		}

		steps := []struct {
			name string
			fn   func() (string, error)
		}{
			{"Phase 0/13: Initializing environment...", func() (string, error) { return internal.InitializeInstaller() }},
			{"Phase 1/13: Installing system packages...", func() (string, error) { return internal.InstallPackages(m.RedisBackend) }},
			{"Phase 2/13: Setting up k3s...", func() (string, error) { return internal.InstallK3s(m.K8sNamespace) }},
			{"Phase 3/13: Configuring nerdctl & permissions...", func() (string, error) { return internal.InstallNerdctl(user) }},
			{"Phase 4/13: Configuring registry...", func() (string, error) {
				return internal.SetupRegistry(m.RegistryType, m.RegistryURL, m.RegistryUser, m.RegistryPass)
			}},
			{"Phase 5/13: Deploying Redis...", func() (string, error) { return internal.InstallRedis(m.RedisBackend, m.RedisURL) }},
			{"Phase 6/13: Setting up WireGuard...", func() (string, error) {
				if m.Mode == "prod" {
					return internal.SetupWireGuard()
				}
				return "Skipped (Dev mode)", nil
			}},
			{"Phase 7/13: Building & installing Nexus binaries...", func() (string, error) {
				return internal.BuildAndInstallBinaries(detectRepoRoot())
			}},
			{"Phase 8/13: Generating mTLS certificates...", func() (string, error) {
				// Always generate (idempotently): in prod the services refuse
				// to run without certs, and having them in dev means a later
				// switch to prod only needs the env flip.
				return internal.SetupMTLSCertificates("prod")
			}},
			{"Phase 9/13: Writing Nexus configuration...", func() (string, error) {
				conf := internal.Config{
					Mode:          m.Mode,
					RedisBackend:  m.RedisBackend,
					RegistryType:  m.RegistryType,
					RegistryURL:   m.RegistryURL,
					RegistryUser:  m.RegistryUser,
					RegistryPass:  m.RegistryPass,
					EnginePort:    m.EnginePort,
					AgentPort:     m.AgentPort,
					K8sNamespace:  m.K8sNamespace,
					RedisURL:      m.RedisURL,
					NodeAgentAddr: "127.0.0.1:50051",
				}
				return internal.WriteConfigFile(home, conf)
			}},
			{"Phase 10/13: Orchestrating systemd services...", func() (string, error) {
				if _, err := internal.SetupServices(m.Mode, m.EnginePort, m.RedisURL, m.RegistryURL, "127.0.0.1:50051", m.K8sNamespace); err != nil {
					return "", err
				}
				return internal.SetupNerdctlSudo(os.Getenv("SUDO_USER"))
			}},
			{"Phase 11/13: Deploying Prometheus & Grafana...", func() (string, error) {
				return internal.SetupMonitoring(m.EnginePort, detectRepoRoot())
			}},
			{"Phase 12/13: Applying Network Policies...", func() (string, error) {
				return internal.SetupNetworkPolicies(m.Mode, m.K8sNamespace)
			}},
			{"Phase 13/13: Finalizing shell completion...", func() (string, error) {
				return internal.SetupShellCompletion(home)
			}},
		}

		if step >= len(steps) {
			return installCompleteMsg{}
		}

		out, err := steps[step].fn()
		if err != nil {
			return installErrorMsg{err}
		}

		nextTask := "Complete"
		if step+1 < len(steps) {
			nextTask = steps[step+1].name
		}

		return taskProgressMsg{
			task:     nextTask,
			progress: float64(step+1) / float64(len(steps)),
			step:     step + 1,
			log:      out,
		}
	}
}

func (m *Model) setupCredentialInputs() {
	m.Inputs = make([]textinput.Model, 2)
	m.Inputs[0] = textinput.New()
	m.Inputs[0].Placeholder = "Username"
	m.Inputs[0].Focus()

	m.Inputs[1] = textinput.New()
	m.Inputs[1].Placeholder = "Password / Token"
	m.Inputs[1].EchoMode = textinput.EchoPassword
	m.Focused = 0
}

func (m *Model) setupPortInputs() {
	m.Inputs = make([]textinput.Model, 2)
	m.Inputs[0] = textinput.New()
	m.Inputs[0].Placeholder = "Engine Port"
	m.Inputs[0].SetValue("8081")
	m.Inputs[0].Focus()

	m.Inputs[1] = textinput.New()
	m.Inputs[1].Placeholder = "Agent Port"
	m.Inputs[1].SetValue("50051")
	m.Focused = 0
}
