package internal

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Mode          string
	RedisBackend  string
	RegistryType  string
	RegistryURL   string
	RegistryUser  string
	RegistryPass  string
	EnginePort    string
	AgentPort     string
	K8sNamespace  string
	RedisURL      string
	NodeAgentAddr string
}

// detectPkgManager mimics the logic in setup.sh
func detectPkgManager() string {
	if _, err := RunCommand("command -v apt-get"); err == nil {
		return "apt"
	}
	if _, err := RunCommand("command -v dnf"); err == nil {
		return "dnf"
	}
	if _, err := RunCommand("command -v yum"); err == nil {
		return "yum"
	}
	if _, err := RunCommand("command -v pacman"); err == nil {
		return "pacman"
	}
	if _, err := RunCommand("command -v zypper"); err == nil {
		return "zypper"
	}
	return "unknown"
}

// InitializeInstaller handles Phase 0: sudo check and log init
func InitializeInstaller() (string, error) {
	// Check if sudo is already authenticated (should be via build-installer.sh)
	if _, err := RunCommand("sudo -n true 2>/dev/null"); err != nil {
		return "", fmt.Errorf("sudo privileges required. Please run via build-installer.sh or run 'sudo -v' first")
	}
	// Init log file
	_, err := RunCommand("sudo touch /var/log/nexus-install.log && sudo chmod 600 /var/log/nexus-install.log")
	if err != nil {
		return "", fmt.Errorf("failed to init log file: %w", err)
	}
	return "Sudo authenticated & logs initialized", nil
}

// resolvePkg maps logical names to distro-specific packages
func resolvePkg(mgr, pkg string) string {
	switch mgr {
	case "apt":
		switch pkg {
		case "redis":
			return "redis-server"
		case "wireguard":
			return "wireguard wireguard-tools"
		case "ca-certs":
			return "ca-certificates"
		case "golang":
			return "golang-go"
		case "rust":
			return "rustc"
		case "cargo":
			return "cargo"
		}
	case "dnf", "yum":
		switch pkg {
		case "ca-certs":
			return "ca-certificates"
		case "wireguard":
			return "wireguard-tools"
		case "build-essential":
			return "development-tools" // logical group
		case "rust":
			return "rust"
		case "cargo":
			return "cargo"
		}
	case "pacman":
		switch pkg {
		case "ca-certs":
			return "ca-certificates"
		case "wireguard":
			return "wireguard-tools"
		case "golang":
			return "go"
		case "rust":
			return "rust"
		case "cargo":
			return "" // Arch 'rust' package already includes cargo
		case "protobuf":
			return "protobuf"
		}
	}
	// Fallback mappings
	if mgr == "apt" && pkg == "protobuf" {
		return "protobuf-compiler"
	}
	if (mgr == "dnf" || mgr == "yum") && pkg == "protobuf" {
		return "protobuf-compiler"
	}
	return pkg
}

// InstallPackages handles Phase 1 with distro detection
func InstallPackages(backend string) (string, error) {
	mgr := detectPkgManager()
	if mgr == "unknown" {
		return "", fmt.Errorf("unsupported package manager")
	}

	// golang, rust, cargo, protobuf are excluded to speed up server/VM installation.
	// They will be dynamically installed in Phase 7 fallback only if prebuilt download fails.
	logicalPkgs := []string{"curl", "wget", "jq", "git", "ca-certs", "iptables", "ipset", "wireguard", "bash-completion"}
	if backend == "host" {
		logicalPkgs = append(logicalPkgs, "redis")
	}

	var resolved []string
	for _, lp := range logicalPkgs {
		p := resolvePkg(mgr, lp)
		if p != "" {
			resolved = append(resolved, p)
		}
	}

	pkgStr := ""
	for _, p := range resolved {
		pkgStr += p + " "
	}

	var cmd string
	switch mgr {
	case "apt":
		cmd = fmt.Sprintf("sudo DEBIAN_FRONTEND=noninteractive apt-get update -y && sudo DEBIAN_FRONTEND=noninteractive apt-get install -y %s", pkgStr)
	case "dnf":
		cmd = fmt.Sprintf("sudo dnf install -y %s", pkgStr)
	case "yum":
		cmd = fmt.Sprintf("sudo yum install -y %s", pkgStr)
	case "pacman":
		cmd = fmt.Sprintf("sudo pacman -S --noconfirm --needed %s", pkgStr)
	case "zypper":
		cmd = fmt.Sprintf("sudo zypper install -y %s", pkgStr)
	}

	return RunCommand(cmd)
}

// InstallCompilers installs compilers needed for local build fallback.
func InstallCompilers() error {
	mgr := detectPkgManager()
	if mgr == "unknown" {
		return fmt.Errorf("unsupported package manager")
	}

	logicalPkgs := []string{"golang", "rust", "cargo", "protobuf"}
	var resolved []string
	for _, lp := range logicalPkgs {
		p := resolvePkg(mgr, lp)
		if p != "" {
			resolved = append(resolved, p)
		}
	}

	pkgStr := ""
	for _, p := range resolved {
		pkgStr += p + " "
	}

	var cmd string
	switch mgr {
	case "apt":
		cmd = fmt.Sprintf("sudo DEBIAN_FRONTEND=noninteractive apt-get install -y %s", pkgStr)
	case "dnf":
		cmd = fmt.Sprintf("sudo dnf install -y %s", pkgStr)
	case "yum":
		cmd = fmt.Sprintf("sudo yum install -y %s", pkgStr)
	case "pacman":
		cmd = fmt.Sprintf("sudo pacman -S --noconfirm --needed %s", pkgStr)
	case "zypper":
		cmd = fmt.Sprintf("sudo zypper install -y %s", pkgStr)
	}

	_, err := RunCommand(cmd)
	return err
}

// InstallK3s handles Phase 2
func InstallK3s(namespace string) (string, error) {
	out := ""
	if _, err := RunCommand("command -v k3s"); err != nil {
		// get.k3s.io installs a service and writes to /etc: it needs root even
		// though the rest of the installer only assumes sudo.
		o, err := RunCommand("curl -sfL https://get.k3s.io | sudo INSTALL_K3S_EXEC=\"--disable=traefik\" sh -")
		if err != nil {
			return o, err
		}
		out += o
	}
	// The API server needs a moment after a fresh install; kubectl calls
	// before that fail the whole install with an unhelpful error.
	ready := false
	for i := 0; i < 30; i++ {
		if _, err := RunCommand("sudo /usr/local/bin/k3s kubectl get nodes"); err == nil {
			ready = true
			break
		}
		RunCommand("sleep 2")
	}
	if !ready {
		return out, fmt.Errorf("k3s API not ready after 60s")
	}
	if o, err := RunCommand("sudo /usr/local/bin/k3s kubectl wait --for=condition=Ready node --all --timeout=120s"); err != nil {
		return out + o, fmt.Errorf("k3s node not Ready: %w", err)
	}
	o, err := RunCommand(fmt.Sprintf("sudo /usr/local/bin/k3s kubectl create namespace %s --dry-run=client -o yaml | sudo /usr/local/bin/k3s kubectl apply -f -", namespace))
	return out + o, err
}

// InstallNerdctl handles Phase 3
func InstallNerdctl(user string) (string, error) {
	out := ""
	arch := "amd64"
	if o, err := RunCommand("uname -m"); err == nil && strings.TrimSpace(o) == "aarch64" {
		arch = "arm64"
	}
	if _, err := RunCommand("command -v nerdctl"); err != nil {
		cmd := fmt.Sprintf(`NV="1.7.6"; NA="%s"; TMPDIR=$(mktemp -d); 
		curl -fsSL "https://github.com/containerd/nerdctl/releases/download/v${NV}/nerdctl-full-${NV}-linux-${NA}.tar.gz" -o "$TMPDIR/nerdctl.tar.gz";
		sudo tar -xzf "$TMPDIR/nerdctl.tar.gz" -C /usr/local bin/nerdctl bin/buildkitd bin/buildctl;
		rm -rf "$TMPDIR"`, arch)
		o, err := RunCommand(cmd)
		if err != nil {
			return o, err
		}
		out += o
	}
	RunCommand("sudo ln -sf /usr/local/bin/nerdctl /usr/bin/nerdctl")

	// CNI plugins: nerdctl's default bridge network needs them in /opt/cni/bin
	// (bridge, host-local, loopback, portmap, firewall, tuning). k3s ships only
	// a subset, so a fresh node dies with `needs CNI plugin "bridge"`.
	if _, err := RunCommand("test -x /opt/cni/bin/bridge -a -x /opt/cni/bin/tuning"); err != nil {
		cmd := fmt.Sprintf(`NA="%s"; V="v1.10.0"; TMPDIR=$(mktemp -d);
		curl -fsSL "https://github.com/containernetworking/plugins/releases/download/${V}/cni-plugins-linux-${NA}-${V}.tgz" -o "$TMPDIR/cni.tgz";
		sudo mkdir -p /opt/cni/bin;
		sudo tar -xzf "$TMPDIR/cni.tgz" -C /opt/cni/bin;
		rm -rf "$TMPDIR"`, arch)
		o, err := RunCommand(cmd)
		if err != nil {
			return o, err
		}
		out += o
	}

	// BuildKit: the backend of `nerdctl build` (challenge images). The
	// binaries may be missing even when nerdctl is installed, so check them
	// separately from the nerdctl block above.
	if _, err := RunCommand("command -v buildkitd buildctl"); err != nil {
		cmd := fmt.Sprintf(`NV="1.7.6"; NA="%s"; TMPDIR=$(mktemp -d);
		curl -fsSL "https://github.com/containerd/nerdctl/releases/download/v${NV}/nerdctl-full-${NV}-linux-${NA}.tar.gz" -o "$TMPDIR/nerdctl.tar.gz";
		sudo tar -xzf "$TMPDIR/nerdctl.tar.gz" -C /usr/local bin/buildkitd bin/buildctl;
		rm -rf "$TMPDIR"`, arch)
		o, err := RunCommand(cmd)
		if err != nil {
			return o, err
		}
		out += o
	}
	// nerdctl looks for the socket at /run/buildkit/buildkitd.sock.
	os.WriteFile("/tmp/buildkitd.service", []byte(`[Unit]
Description=BuildKit
[Service]
ExecStart=/usr/local/bin/buildkitd --addr unix:///run/buildkit/buildkitd.sock
Restart=always
[Install]
WantedBy=multi-user.target
`), 0644)
	RunCommand("sudo mv /tmp/buildkitd.service /etc/systemd/system/buildkitd.service")
	RunCommand("sudo systemctl daemon-reload")
	RunCommand("sudo systemctl enable --now buildkitd")

	RunCommand(fmt.Sprintf("sudo groupadd -f nexus && sudo usermod -aG nexus %s", user))
	o2, err := RunCommand("sudo chown root:nexus /run/k3s/containerd/containerd.sock && sudo chmod 660 /run/k3s/containerd/containerd.sock")
	out += o2

	// k3s recreates the socket root:root on every restart, so reapply the
	// group after the fact with a path unit (mirrors deploy/setup.sh).
	socketFixSvc := `[Unit]
Description=Fix Nexus Containerd Socket Permissions
After=k3s.service

[Service]
Type=oneshot
ExecStart=/usr/bin/chown root:nexus /run/k3s/containerd/containerd.sock
ExecStart=/usr/bin/chmod 660 /run/k3s/containerd/containerd.sock
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
`
	socketFixPath := `[Unit]
Description=Watch Nexus Containerd Socket

[Path]
PathExists=/run/k3s/containerd/containerd.sock

[Install]
WantedBy=multi-user.target
`
	os.WriteFile("/tmp/nexus-socket-fix.service", []byte(socketFixSvc), 0644)
	os.WriteFile("/tmp/nexus-socket-fix.path", []byte(socketFixPath), 0644)
	RunCommand("sudo mv /tmp/nexus-socket-fix.service /tmp/nexus-socket-fix.path /etc/systemd/system/")
	RunCommand("sudo systemctl daemon-reload")
	RunCommand("sudo systemctl enable --now nexus-socket-fix.path")

	// BuildKit Setup (Ported from setup.sh Phase 3.5)
	if _, err := RunCommand("systemctl is-active buildkit"); err != nil {
		bkSvc := `[Unit]
Description=BuildKit
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/buildkitd
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target`
		if err := os.WriteFile("/tmp/buildkit.service", []byte(bkSvc), 0644); err != nil {
			return out, err
		}
		RunCommand("sudo mv /tmp/buildkit.service /etc/systemd/system/")
		RunCommand("sudo systemctl daemon-reload")
		if o, err := RunCommand("sudo systemctl enable --now buildkit"); err != nil {
			return out + o, fmt.Errorf("buildkit failed to start: %w", err)
		}
		out += "BuildKit configured and started\n"
	}

	return out, err
}

// SetupRegistry handles Phase 4
func SetupRegistry(regType, regURL, user, pass string) (string, error) {
	const nerdctl = "sudo /usr/local/bin/nerdctl --address /run/k3s/containerd/containerd.sock"
	switch regType {
	case "local":
		// A stopped container named nexus-registry also matches ps -a; only
		// skip when it is actually running, otherwise run fails on the name.
		if _, err := RunCommand(nerdctl + " ps --filter name=nexus-registry --format '{{.Names}}' | grep -q nexus-registry"); err == nil {
			return "Registry already running, skipping...", nil
		}
		if _, err := RunCommand(nerdctl + " rm -f nexus-registry"); err != nil {
			return "", err
		}
		out, err := RunCommand(nerdctl + " run -d --name nexus-registry --restart always -p 5000:5000 -v /var/lib/nexus-registry:/var/lib/registry registry:2")
		if err != nil {
			return out, err
		}
		// Without the mirror k3s tries HTTPS against the plain-HTTP local
		// registry and every image pull fails. k3s reloads this file.
		registries := "mirrors:\n  \"localhost:5000\":\n    endpoint: [\"http://localhost:5000\"]\n  \"127.0.0.1:5000\":\n    endpoint: [\"http://127.0.0.1:5000\"]\n"
		if _, err := RunCommand("sudo mkdir -p /etc/rancher/k3s && printf '" + registries + "' | sudo tee /etc/rancher/k3s/registries.yaml > /dev/null"); err != nil {
			return out, err
		}
		return out + "Registry running; containerd mirror configured for localhost:5000\n", nil
	case "dockerhub", "ghcr":
		if user != "" && pass != "" {
			host := "docker.io"
			if regType == "ghcr" {
				host = "ghcr.io"
			}
			return RunCommandSecret(fmt.Sprintf("echo %s | sudo /usr/local/bin/nerdctl --address /run/k3s/containerd/containerd.sock login %s -u %s --password-stdin", pass, host, user))
		}
	case "ecr", "custom":
		if user != "" && pass != "" && regURL != "" {
			return RunCommandSecret(fmt.Sprintf("echo %s | sudo /usr/local/bin/nerdctl --address /run/k3s/containerd/containerd.sock login %s -u %s --password-stdin", pass, regURL, user))
		}
	}
	return "No registry auth required", nil
}

// InstallRedis handles Phase 5
func InstallRedis(backend, url string) (string, error) {
	if backend == "nerdctl" {
		if _, err := RunCommand("sudo /usr/local/bin/nerdctl --address /run/k3s/containerd/containerd.sock ps -a | grep nexus-redis"); err == nil {
			// A failed earlier run can leave it stopped; starting a running
			// container is a no-op, so just ensure it is up.
			if _, err := RunCommand("sudo /usr/local/bin/nerdctl --address /run/k3s/containerd/containerd.sock start nexus-redis"); err != nil {
				return "", err
			}
			return "Redis container already existed, ensured running...", nil
		}
		if _, err := RunCommand("sudo mkdir -p /var/lib/nexus/redis"); err != nil {
			return "", err
		}
		// Bind loopback only: nothing outside the node (VPN peers included) has
		// any reason to reach the engine's state store.
		out, err := RunCommand("sudo /usr/local/bin/nerdctl --address /run/k3s/containerd/containerd.sock run -d --name nexus-redis --restart always -p 127.0.0.1:6379:6379 -v /var/lib/nexus/redis:/data redis:7-alpine redis-server --appendonly yes --save \"60 1000\"")
		if err != nil {
			return out, err
		}
		// Wait until Redis actually accepts connections before the engine
		// starts and exits on a refused connection.
		for i := 0; i < 15; i++ {
			if _, err := RunCommand("sudo /usr/local/bin/nerdctl --address /run/k3s/containerd/containerd.sock exec nexus-redis redis-cli ping"); err == nil {
				return out + "Redis ready\n", nil
			}
			RunCommand("sleep 1")
		}
		return out, fmt.Errorf("redis container started but not answering on 127.0.0.1:6379")
	}
	svc := "redis"
	if _, err := RunCommand("systemctl list-unit-files redis-server.service"); err == nil {
		svc = "redis-server"
	}
	return RunCommand(fmt.Sprintf("sudo systemctl enable %s && sudo systemctl start %s", svc, svc))
}

// SetupWireGuard handles Phase 6
func SetupWireGuard() (string, error) {
	if _, err := os.Stat("/etc/wireguard/wg0.conf"); err == nil {
		return "WireGuard config already exists", nil
	}
	cmd := `sudo mkdir -p /etc/wireguard && sudo chmod 700 /etc/wireguard;
	WG_KEY=$(wg genkey);
	WG_PUB=$(echo "$WG_KEY" | wg pubkey);
	DEF_IF=$(ip -o route show default 2>/dev/null | awk '{print $5; exit}');
	DEF_IF=${DEF_IF:-eth0};
	echo "[Interface]
Address = 10.8.0.1/22
ListenPort = 51820
PrivateKey = $WG_KEY
PostUp = iptables -A FORWARD -i wg0 -j ACCEPT; iptables -t nat -A POSTROUTING -o $DEF_IF -j MASQUERADE
PostDown = iptables -D FORWARD -i wg0 -j ACCEPT; iptables -t nat -D POSTROUTING -o $DEF_IF -j MASQUERADE" | sudo tee /etc/wireguard/wg0.conf > /dev/null;
	sudo chmod 600 /etc/wireguard/wg0.conf;
	sudo systemctl enable wg-quick@wg0 && sudo systemctl start wg-quick@wg0;
	echo $WG_PUB`
	return RunCommand(cmd)
}

var Version = "v0.1.2-beta"

// BuildAndInstallBinaries handles Phase 7.
func BuildAndInstallBinaries(repoRoot string) (string, error) {
	out := ""
	arch := DetectArch()
	releaseTag := os.Getenv("NEXUS_INSTALLER_VERSION")
	if releaseTag == "" {
		releaseTag = Version
	}
	if strings.HasSuffix(releaseTag, "-dev") {
		releaseTag = "latest-dev"
	}
	baseURL := fmt.Sprintf("https://gitlab.com/api/v4/projects/abhi-vmlinuz%%2Fnexus-framework/packages/generic/nexus-framework/%s", releaseTag)
	// Override for a private GitLab endpoint or a local mirror of the
	// prebuilt binaries (the default package is not reliably reachable).
	if override := os.Getenv("NEXUS_BINARY_BASE_URL"); override != "" {
		baseURL = strings.TrimSuffix(override, "/")
	}

	binaries := []string{"nexus-engine", "nexus", "nexus-node-agent"}
	binaryMap := map[string]string{
		"nexus-engine":     "nexus-engine",
		"nexus":            "nexus-cli",
		"nexus-node-agent": "nexus-node-agent",
	}

	// 1. Try Hybrid Path (Download)
	downloaded := true
	tmpDir := "/tmp/nexus-install"
	os.MkdirAll(tmpDir, 0755)

	out += fmt.Sprintf("Attempting to download prebuilt binaries for %s...\n", arch)

	// Download checksums.txt first
	checksumsURL := baseURL + "/checksums.txt"
	checksumsPath := filepath.Join(tmpDir, "checksums.txt")
	if err := DownloadFile(checksumsURL, checksumsPath); err != nil {
		// Try legacy fallback with "nexus-oss" package name
		out += fmt.Sprintf("Download failed under 'nexus-framework' package: %v. Retrying with legacy 'nexus-oss' package...\n", err)
		baseURL = fmt.Sprintf("https://gitlab.com/api/v4/projects/abhi-vmlinuz%%2Fnexus-framework/packages/generic/nexus-oss/%s", releaseTag)
		checksumsURL = baseURL + "/checksums.txt"
		if errFallback := DownloadFile(checksumsURL, checksumsPath); errFallback != nil {
			out += fmt.Sprintf("Download failed (checksums fallback): %v. Falling back to local build.\n", errFallback)
			downloaded = false
		}
	}

	if downloaded {
		for _, bin := range binaries {
			artifactName := fmt.Sprintf("%s-linux-%s", binaryMap[bin], arch)
			destPath := filepath.Join(tmpDir, bin)
			url := fmt.Sprintf("%s/%s", baseURL, artifactName)

			if err := DownloadFile(url, destPath); err != nil {
				out += fmt.Sprintf("Download failed (%s): %v. Falling back to local build.\n", bin, err)
				downloaded = false
				break
			}

			if err := VerifyChecksum(destPath, checksumsPath, artifactName); err != nil {
				out += fmt.Sprintf("Checksum verification failed (%s): %v. Falling back to local build.\n", bin, err)
				downloaded = false
				break
			}
		}
	}

	// 2. Install Binaries
	if downloaded {
		out += "Installing prebuilt binaries...\n"
		for _, bin := range binaries {
			src := filepath.Join(tmpDir, bin)
			dest := filepath.Join("/usr/local/bin", bin)
			if _, err := RunCommand(fmt.Sprintf("sudo install -m755 %s %s", src, dest)); err != nil {
				return out, fmt.Errorf("failed to install %s: %w", bin, err)
			}
		}
	} else {
		// ── Fallback: Local Build ─────────────────────────────────────────────
		if repoRoot == "" {
			return out, fmt.Errorf("no nexus source checkout found: run the installer from the repo root (or set NEXUS_REPO_ROOT) so the binaries can be built")
		}
		out += "Starting local build fallback...\n"
		out += "Installing required compiler packages (Go, Rust, Protobuf) for local compilation...\n"
		if err := InstallCompilers(); err != nil {
			return out, fmt.Errorf("failed to install compilers: %w", err)
		}

		// Paths
		enginePath := filepath.Join(repoRoot, "nexus-engine")
		cliPath := filepath.Join(repoRoot, "nexus-cli")
		agentPath := filepath.Join(repoRoot, "nexus-node-agent")

		// Build Engine
		// install, not mv: mv refuses when the destination is a hardlink of
		// the source (seen with a cargo build output).
		_, err := RunCommand(fmt.Sprintf("cd %s && go build -o /tmp/nexus-engine ./cmd && sudo install -m755 /tmp/nexus-engine /usr/local/bin/nexus-engine", enginePath))
		if err != nil {
			return out, fmt.Errorf("engine build failed: %w", err)
		}
		out += "Nexus Engine built and installed locally\n"

		// Build CLI
		_, err = RunCommand(fmt.Sprintf("cd %s && go build -o /tmp/nexus . && sudo install -m755 /tmp/nexus /usr/local/bin/nexus", cliPath))
		if err != nil {
			return out, fmt.Errorf("cli build failed: %w", err)
		}
		out += "Nexus CLI built and installed locally\n"

		// Build Agent (Rust)
		_, err = RunCommand(fmt.Sprintf("cd %s && cargo build --release && sudo install -m755 target/release/nexus-node-agent /usr/local/bin/nexus-node-agent", agentPath))
		if err != nil {
			return out, fmt.Errorf("agent build failed: %w", err)
		}
		out += "Nexus Node Agent built and installed locally\n"
	}

	// Create symlinks in /usr/bin to resolve sudo secure_path issues on RHEL/CentOS/Rocky
	for _, bin := range binaries {
		RunCommand(fmt.Sprintf("sudo ln -sf /usr/local/bin/%s /usr/bin/%s", bin, bin))
	}

	// Restore SELinux contexts
	RestoreSELinux([]string{"/usr/local/bin/nexus", "/usr/local/bin/nexus-engine", "/usr/local/bin/nexus-node-agent"})

	return out, nil
}

// WriteConfigFile handles the Nexus config JSON
func WriteConfigFile(home string, conf Config) (string, error) {
	dir := filepath.Join(home, ".config", "nexus")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}

	// Generate or preserve API key (needed for both config.json and engine.env)
	apiKey := ""
	// engine.env is 0600 root; the installer may run as a sudo user, so read
	// it through sudo rather than os.ReadFile (which would fail and mint a
	// fresh key on every re-install).
	existingEnv, _ := RunCommand("sudo cat /etc/nexus/engine.env 2>/dev/null")
	for _, line := range strings.Split(existingEnv, "\n") {
		if strings.HasPrefix(line, "NEXUS_API_KEY=") {
			apiKey = strings.TrimSpace(strings.TrimPrefix(line, "NEXUS_API_KEY="))
			break
		}
	}
	if apiKey == "" {
		bytes := make([]byte, 32)
		if _, err := rand.Read(bytes); err == nil {
			apiKey = hex.EncodeToString(bytes)
		}
	}

	content := fmt.Sprintf(`{
  "engine": {
    "url": "http://localhost:%s",
    "mode": "%s"
  },
  "registry": {
    "type": "%s",
    "url": "%s",
    "auth": {
      "type": "none",
      "username": "%s",
      "password": "%s"
    }
  },
  "redis": {
    "url": "%s"
  },
  "node_agent": {
    "addr": "%s"
  },
  "k8s": {
    "namespace": "%s"
  },
  "api_key": "%s"
}`, conf.EnginePort, conf.Mode, conf.RegistryType, conf.RegistryURL, conf.RegistryUser, conf.RegistryPass, conf.RedisURL, conf.NodeAgentAddr, conf.K8sNamespace, apiKey)

	err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(content), 0600)
	if err != nil {
		return "", err
	}

	// Change ownership of the target user's config directory to the non-root user
	user := os.Getenv("USER")
	if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" {
		user = sudoUser
	}
	RunCommand(fmt.Sprintf("sudo chown -R %s:%s %s", user, user, dir))

	// If running as root, and the target home is not /root, also write to /root for convenience
	if os.Getuid() == 0 && home != "/root" {
		rootDir := "/root/.config/nexus"
		if err := os.MkdirAll(rootDir, 0700); err == nil {
			_ = os.WriteFile(filepath.Join(rootDir, "config.json"), []byte(content), 0600)
		}
	}

	// Also write the system-wide environment configuration for the systemd services
	etcDir := "/etc/nexus"
	insecure := "true"
	if conf.Mode == "prod" {
		insecure = "false"
	}

	envContent := fmt.Sprintf(`NEXUS_MODE=%s
NEXUS_PORT=%s
NEXUS_REDIS_URL=%s
NEXUS_K3S_NAMESPACE=%s
NEXUS_REGISTRY_URL=%s
NEXUS_REGISTRY_AUTH_TYPE=%s
NEXUS_REGISTRY_AUTH_USERNAME=%s
NEXUS_REGISTRY_AUTH_PASSWORD=%s
NEXUS_NODE_AGENT_ADDR=%s
NEXUS_NODE_AGENT_INSECURE=%s
NEXUS_API_KEY=%s
NEXUS_ENV_IMAGE=nexus-kali-slim:latest
NEXUS_ARTIFACT_ROOT=/var/lib/nexus/artifacts
NEXUS_MAX_SESSIONS=250
`, conf.Mode, conf.EnginePort, conf.RedisURL, conf.K8sNamespace, conf.RegistryURL, conf.RegistryType, conf.RegistryUser, conf.RegistryPass, conf.NodeAgentAddr, insecure, apiKey)

	// Keep keys this installer does not manage (NEXUS_WG_ENDPOINT,
	// NEXUS_WS_PROXY_ADDR, per-machine overrides) instead of dropping them.
	managed := map[string]bool{}
	for _, line := range strings.Split(envContent, "\n") {
		if k, _, ok := strings.Cut(line, "="); ok {
			managed[k] = true
		}
	}
	for _, line := range strings.Split(existingEnv, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, _, ok := strings.Cut(line, "=")
		if !ok || managed[k] {
			continue
		}
		envContent += line + "\n"
	}

	if _, err := RunCommand("sudo mkdir -p /var/lib/nexus/artifacts && sudo chmod 755 /var/lib/nexus/artifacts"); err != nil {
		return "", err
	}

	tmpEnv := "/tmp/nexus-engine.env"
	if err := os.WriteFile(tmpEnv, []byte(envContent), 0600); err != nil {
		return "", err
	}
	if _, err := RunCommand("sudo mkdir -p " + etcDir); err != nil {
		return "", err
	}
	if _, err := RunCommand(fmt.Sprintf("sudo mv %s %s/engine.env", tmpEnv, etcDir)); err != nil {
		return "", err
	}
	if _, err := RunCommand(fmt.Sprintf("sudo chmod 600 %s/engine.env", etcDir)); err != nil {
		return "", err
	}

	return "Configuration written to " + filepath.Join(dir, "config.json") + " and " + filepath.Join(etcDir, "engine.env"), nil
}

// SetupMTLSCertificates handles mTLS generation
func SetupMTLSCertificates(mode string) (string, error) {
	if mode == "dev" {
		return "Dev mode: skipping mTLS cert generation", nil
	}

	certDir := "/etc/nexus"
	RunCommand("sudo mkdir -p " + certDir)

	// Idempotent: keep an existing CA so a re-run cannot invalidate certs
	// that are already deployed.
	if _, err := RunCommand(fmt.Sprintf("sudo test -f %s/ca.crt", certDir)); err != nil {
		if out, err := RunCommand(fmt.Sprintf("sudo openssl req -x509 -newkey rsa:4096 -days 3650 -nodes -keyout %s/ca.key -out %s/ca.crt -subj '/CN=Nexus Root CA' -addext 'basicConstraints=critical,CA:TRUE'", certDir, certDir)); err != nil {
			return out, err
		}
	}

	// Server cert (node agent). The engine dials localhost:50051, so the SAN
	// must cover the name it dials or Go's TLS verification fails.
	extFile := "/tmp/nexus-agent-ext.txt"
	os.WriteFile(extFile, []byte("subjectAltName=DNS:localhost,IP:127.0.0.1\nextendedKeyUsage=serverAuth\n"), 0644)
	if out, err := RunCommand(fmt.Sprintf("sudo openssl req -newkey rsa:4096 -nodes -keyout %s/agent-server.key -out %s/agent-server.csr -subj '/CN=localhost'", certDir, certDir)); err != nil {
		return out, err
	}
	if out, err := RunCommand(fmt.Sprintf("sudo openssl x509 -req -in %s/agent-server.csr -CA %s/ca.crt -CAkey %s/ca.key -CAcreateserial -out %s/agent-server.crt -days 365 -extfile %s", certDir, certDir, certDir, certDir, extFile)); err != nil {
		return out, err
	}
	os.Remove(extFile)

	// Client cert (engine).
	extFile = "/tmp/nexus-client-ext.txt"
	os.WriteFile(extFile, []byte("extendedKeyUsage=clientAuth\n"), 0644)
	if out, err := RunCommand(fmt.Sprintf("sudo openssl req -newkey rsa:4096 -nodes -keyout %s/agent-client.key -out %s/agent-client.csr -subj '/CN=nexus-engine'", certDir, certDir)); err != nil {
		return out, err
	}
	if out, err := RunCommand(fmt.Sprintf("sudo openssl x509 -req -in %s/agent-client.csr -CA %s/ca.crt -CAkey %s/ca.key -CAserial %s/ca.srl -out %s/agent-client.crt -days 365 -extfile %s", certDir, certDir, certDir, certDir, certDir, extFile)); err != nil {
		return out, err
	}
	os.Remove(extFile)
	RunCommand(fmt.Sprintf("sudo rm -f %s/*.csr", certDir))

	// Keys are root-only; certs are public material.
	if out, err := RunCommand(fmt.Sprintf("sudo chmod 600 %s/*.key && sudo chmod 644 %s/*.crt", certDir, certDir)); err != nil {
		return out, err
	}

	return "mTLS certificates generated in " + certDir, nil
}

// SetupServices handles systemd setup
func SetupServices(mode, port, redisURL, regURL, agentAddr, namespace string) (string, error) {
	insecure := "true"
	if mode == "prod" {
		insecure = "false"
	}

	agentSvc := fmt.Sprintf(`[Unit]
Description=Nexus Framework Node Agent
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/nexus-node-agent
Restart=on-failure
RestartSec=5
Environment=NEXUS_MODE=%s
Environment=NODE_AGENT_LISTEN_ADDR=127.0.0.1:50051
Environment=NODE_AGENT_INSECURE=%s
Environment=NODE_AGENT_TLS_CERT=/etc/nexus/agent-server.crt
Environment=NODE_AGENT_TLS_KEY=/etc/nexus/agent-server.key
Environment=NODE_AGENT_CA_CERT=/etc/nexus/ca.crt
Environment=RUST_LOG=nexus_node_agent=info,info
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW
StandardOutput=journal
SyslogIdentifier=nexus-node-agent

[Install]
WantedBy=multi-user.target`, mode, insecure)

	engineSvc := fmt.Sprintf(`[Unit]
Description=Nexus Framework Engine
Wants=k3s.service
After=network.target nexus-node-agent.service k3s.service

[Service]
Type=simple
ExecStart=/usr/local/bin/nexus-engine
Restart=on-failure
RestartSec=5
EnvironmentFile=-/etc/nexus/engine.env
Environment=KUBECONFIG=/etc/rancher/k3s/k3s.yaml
Environment=CONTAINERD_ADDRESS=/run/k3s/containerd/containerd.sock
Environment=CONTAINERD_NAMESPACE=k8s.io

[Install]
WantedBy=multi-user.target`)

	if err := os.WriteFile("/tmp/nexus-node-agent.service", []byte(agentSvc), 0644); err != nil {
		return "", err
	}
	if err := os.WriteFile("/tmp/nexus-engine.service", []byte(engineSvc), 0644); err != nil {
		return "", err
	}

	RunCommand("sudo mv /tmp/nexus-node-agent.service /etc/systemd/system/")
	RunCommand("sudo mv /tmp/nexus-engine.service /etc/systemd/system/")
	// restorecon only exists on SELinux distros (Fedora/RHEL); on Ubuntu the
	// unguarded call printed "command not found" into the install log.
	if _, err := RunCommand("command -v restorecon"); err == nil {
		RunCommand("sudo restorecon -v /etc/systemd/system/nexus-*.service")
	}
	RunCommand("sudo systemctl daemon-reload")
	RunCommand("sudo systemctl enable nexus-node-agent nexus-engine")
	if o, err := RunCommand("sudo systemctl restart nexus-node-agent"); err != nil {
		return o, fmt.Errorf("node agent failed to start: %w", err)
	}
	if o, err := RunCommand("sudo systemctl restart nexus-engine"); err != nil {
		return o, fmt.Errorf("engine failed to start: %w", err)
	}
	// restart returns before the process can crash; confirm both stayed up.
	RunCommand("sleep 3")
	for _, svc := range []string{"nexus-node-agent", "nexus-engine"} {
		if o, err := RunCommand("sudo systemctl is-active " + svc); err != nil {
			return o, fmt.Errorf("%s is not active after start: %w", svc, err)
		}
	}
	return "nexus-node-agent and nexus-engine running", nil
}

// SetupMonitoring deploys the host-level observability stack: a loopback
// kubectl proxy, kube-state-metrics, Prometheus, and Grafana.
//
// Mirrors the "Phase 8.5" block in deploy/setup.sh. Scrapes reach the cluster
// through kubectl proxy so no ServiceAccount, ClusterRole, NodePort, or kubelet
// TLS configuration is needed.
func SetupMonitoring(port, repoRoot string) (string, error) {
	const nerdctl = "sudo /usr/local/bin/nerdctl --address /run/k3s/containerd/containerd.sock"

	src := filepath.Join(repoRoot, "deploy", "monitoring")
	if _, err := os.Stat(src); err != nil {
		return "deploy/monitoring not found, skipping monitoring stack", nil
	}

	dir := "/etc/nexus/monitoring"
	user := os.Getenv("SUDO_USER")
	if user == "" {
		user = os.Getenv("USER")
	}
	for _, d := range []string{
		dir,
		filepath.Join(dir, "grafana", "provisioning", "datasources"),
		filepath.Join(dir, "grafana", "provisioning", "dashboards"),
		filepath.Join(dir, "grafana", "dashboards"),
	} {
		if _, err := RunCommand("sudo mkdir -p " + d); err != nil {
			return "", err
		}
	}
	// Later steps write into this tree as the installing user.
	if _, err := RunCommand(fmt.Sprintf("sudo chown -R %s: %s", user, dir)); err != nil {
		return "", err
	}

	copies := map[string]string{
		"rules.yaml":              filepath.Join(dir, "rules.yaml"),
		"kube-state-metrics.yaml": filepath.Join(dir, "kube-state-metrics.yaml"),
		"grafana/provisioning/datasources/prometheus.yml": filepath.Join(dir, "grafana", "provisioning", "datasources", "prometheus.yml"),
		"grafana/provisioning/dashboards/nexus.yml":       filepath.Join(dir, "grafana", "provisioning", "dashboards", "nexus.yml"),
		"grafana-dashboard.json":                          filepath.Join(dir, "grafana", "dashboards", "nexus.json"),
	}
	for rel, dst := range copies {
		if err := copyFile(filepath.Join(src, rel), dst); err != nil {
			// Grafana provisioning files are optional; Prometheus,
			// node-exporter and kube-state-metrics work without them.
			if os.IsNotExist(err) {
				continue
			}
			return "", fmt.Errorf("copy %s: %w", rel, err)
		}
	}

	// k3s allows the node name to differ from the hostname, and a wrong name
	// silently breaks the cAdvisor scrape, so read it from the cluster.
	nodeName := "nexus-server"
	if out, err := RunCommand("sudo k3s kubectl get nodes -o jsonpath='{.items[0].metadata.name}'"); err == nil {
		if trimmed := strings.TrimSpace(out); trimmed != "" {
			nodeName = trimmed
		}
	}

	cfg, err := os.ReadFile(filepath.Join(src, "prometheus.yml"))
	if err != nil {
		return "", err
	}
	rendered := strings.ReplaceAll(string(cfg), "__NODE_NAME__", nodeName)
	rendered = strings.ReplaceAll(rendered, "__ENGINE_PORT__", port)
	if err := os.WriteFile(filepath.Join(dir, "prometheus.yml"), []byte(rendered), 0644); err != nil {
		return "", err
	}

	// Prometheus reads the key from a file so it never shows up in `ps`.
	apiKey := "none"
	if env, err := os.ReadFile("/etc/nexus/engine.env"); err == nil {
		for _, line := range strings.Split(string(env), "\n") {
			if strings.HasPrefix(line, "NEXUS_API_KEY=") {
				apiKey = strings.TrimSpace(strings.TrimPrefix(line, "NEXUS_API_KEY="))
				break
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "api-key"), []byte(apiKey), 0600); err != nil {
		return "", err
	}

	// Grafana admin password: generated once, preserved on re-install.
	passPath := filepath.Join(dir, "grafana-admin.txt")
	grafanaPass := ""
	if existing, err := os.ReadFile(passPath); err == nil {
		grafanaPass = strings.TrimSpace(string(existing))
	}
	if grafanaPass == "" {
		buf := make([]byte, 16)
		if _, err := rand.Read(buf); err == nil {
			grafanaPass = hex.EncodeToString(buf)
		}
		if err := os.WriteFile(passPath, []byte(grafanaPass), 0600); err != nil {
			return "", err
		}
	}

	proxyUnit := `[Unit]
Description=Nexus k3s API proxy (loopback only, for Prometheus scrapes)
After=k3s.service
Requires=k3s.service

[Service]
Type=simple
ExecStart=/usr/local/bin/k3s kubectl proxy --port=8001 --address=127.0.0.1 --kubeconfig=/etc/rancher/k3s/k3s.yaml
Restart=always
RestartSec=5
StandardOutput=journal
SyslogIdentifier=nexus-kubectl-proxy

[Install]
WantedBy=multi-user.target
`
	if err := os.WriteFile("/tmp/nexus-kubectl-proxy.service", []byte(proxyUnit), 0644); err != nil {
		return "", err
	}
	if _, err := RunCommand("sudo mv /tmp/nexus-kubectl-proxy.service /etc/systemd/system/ && sudo systemctl daemon-reload && sudo systemctl enable --now nexus-kubectl-proxy"); err != nil {
		return "", err
	}

	if _, err := RunCommand("sudo k3s kubectl apply -f " + dir + "/kube-state-metrics.yaml"); err != nil {
		return "", err
	}

	// Prometheus runs as uid 0 so the 0600 api-key stays readable without
	// loosening its mode.
	RunCommand(nerdctl + " rm -f nexus-prometheus")
	RunCommand("sudo mkdir -p /var/lib/nexus-prometheus")
	promCmd := fmt.Sprintf(`%s run -d --name nexus-prometheus --restart always --network host --user 0 --cpus 1 --memory 512m `+
		`-v %s/prometheus.yml:/etc/prometheus/prometheus.yml:ro `+
		`-v %s/rules.yaml:/etc/prometheus/rules.yaml:ro `+
		`-v %s/api-key:/etc/prometheus/api-key:ro `+
		`-v /var/lib/nexus-prometheus:/prometheus `+
		`prom/prometheus:v2.54.1 --config.file=/etc/prometheus/prometheus.yml `+
		`--storage.tsdb.path=/prometheus --storage.tsdb.retention.time=30d --storage.tsdb.retention.size=2GB`,
		nerdctl, dir, dir, dir)
	if _, err := RunCommand(promCmd); err != nil {
		return "", err
	}

	RunCommand(nerdctl + " rm -f nexus-node-exporter")
	nodeExpCmd := fmt.Sprintf(`%s run -d --name nexus-node-exporter --restart always --network host --pid host -v /:/host:ro,rslave prom/node-exporter:v1.8.2 --path.rootfs=/host`, nerdctl)
	RunCommand(nodeExpCmd)

	// Grafana's image runs as uid 472, so its data directory must match.
	RunCommand(nerdctl + " rm -f nexus-grafana")
	RunCommand("sudo mkdir -p /var/lib/nexus-grafana && sudo chown -R 472:472 /var/lib/nexus-grafana")
	grafanaCmd := fmt.Sprintf(`%s run -d --name nexus-grafana --restart always --network host --cpus 1 --memory 512m `+
		`-v %s/grafana/provisioning:/etc/grafana/provisioning:ro `+
		`-v %s/grafana/dashboards:/var/lib/grafana/dashboards:ro `+
		`-v /var/lib/nexus-grafana:/var/lib/grafana `+
		`-e GF_SECURITY_ADMIN_USER=admin -e GF_SECURITY_ADMIN_PASSWORD=%s `+
		`-e GF_USERS_ALLOW_SIGN_UP=false -e GF_AUTH_ANONYMOUS_ENABLED=false `+
		`-e GF_ANALYTICS_REPORTING_ENABLED=false -e GF_ANALYTICS_CHECK_FOR_UPDATES=false `+
		`grafana/grafana:11.2.0`,
		nerdctl, dir, dir, grafanaPass)
	if _, err := RunCommand(grafanaCmd); err != nil {
		return "", err
	}

	if _, err := RunCommand("sleep 10 && curl -sf -o /dev/null http://127.0.0.1:9090/-/ready"); err != nil {
		return "", fmt.Errorf("prometheus did not become ready: %w", err)
	}

	return fmt.Sprintf("Prometheus on :9090 and Grafana on :3000 (admin / %s)", grafanaPass), nil
}

// copyFile writes src to dst with 0644 permissions, creating no directories.
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0644)
}

// SetupNerdctlSudo grants the installing user scoped passwordless sudo for
// nerdctl only. Non-root nerdctl ignores --address and falls back to a
// rootless socket that doesn't exist, so without this every manual nerdctl
// call needs a password. Engine (root) is unaffected either way.
func SetupNerdctlSudo(user string) (string, error) {
	if user == "" {
		if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" {
			user = sudoUser
		}
	}
	if user == "" || user == "root" {
		return "Skipped nerdctl sudoers entry (no non-root installing user)", nil
	}
	entry := fmt.Sprintf("%s ALL=(ALL) NOPASSWD: /usr/local/bin/nerdctl\n", user)
	if err := os.WriteFile("/tmp/nexus-nerdctl", []byte(entry), 0440); err != nil {
		return "", err
	}
	if _, err := RunCommand("sudo mv /tmp/nexus-nerdctl /etc/sudoers.d/nexus-nerdctl && sudo chmod 440 /etc/sudoers.d/nexus-nerdctl"); err != nil {
		return "", err
	}
	if out, err := RunCommand("sudo visudo -c -q"); err != nil {
		RunCommand("sudo rm -f /etc/sudoers.d/nexus-nerdctl")
		return out, fmt.Errorf("sudoers check failed, entry removed: %w", err)
	}
	return fmt.Sprintf("Passwordless sudo granted for nerdctl (%s)", user), nil
}

// SetupShellCompletion adds the nexus completion command to the user's shell profile.
func SetupShellCompletion(home string) (string, error) {
	var summary []string

	// 1. Bash Completion
	if bashScript, err := RunCommand("/usr/local/bin/nexus completion bash"); err == nil && len(strings.TrimSpace(bashScript)) > 100 {
		tmpFile := "/tmp/nexus-completion-bash"
		if err := os.WriteFile(tmpFile, []byte(bashScript), 0644); err == nil {
			// Try modern path first
			if _, err := RunCommand("sudo mkdir -p /usr/share/bash-completion/completions"); err == nil {
				if _, err := RunCommand(fmt.Sprintf("sudo mv %s /usr/share/bash-completion/completions/nexus && sudo chmod 644 /usr/share/bash-completion/completions/nexus", tmpFile)); err == nil {
					summary = append(summary, "Bash (system-wide)")
				}
			}
			// Try legacy fallback if modern path was not written
			if len(summary) == 0 {
				if _, err := RunCommand("sudo mkdir -p /etc/bash_completion.d"); err == nil {
					if _, err := RunCommand(fmt.Sprintf("sudo mv %s /etc/bash_completion.d/nexus && sudo chmod 644 /etc/bash_completion.d/nexus", tmpFile)); err == nil {
						summary = append(summary, "Bash (legacy)")
					}
				}
			}
			os.Remove(tmpFile) // Clean up temp file if still there
		}
	} else if err != nil {
		// Log error
		RunCommand(fmt.Sprintf("echo 'Bash completion generation failed: %s' | sudo tee -a /var/log/nexus-install.log > /dev/null", strings.ReplaceAll(err.Error(), "'", "'\\''")))
	}

	// 2. Zsh Completion
	if zshScript, err := RunCommand("/usr/local/bin/nexus completion zsh"); err == nil && len(strings.TrimSpace(zshScript)) > 100 {
		tmpFile := "/tmp/nexus-completion-zsh"
		if err := os.WriteFile(tmpFile, []byte(zshScript), 0644); err == nil {
			if _, err := RunCommand("sudo mkdir -p /usr/share/zsh/vendor-completions"); err == nil {
				if _, err := RunCommand(fmt.Sprintf("sudo mv %s /usr/share/zsh/vendor-completions/_nexus && sudo chmod 644 /usr/share/zsh/vendor-completions/_nexus", tmpFile)); err == nil {
					summary = append(summary, "Zsh (system-wide)")
				}
			}
			os.Remove(tmpFile)
		}
	} else if err != nil {
		RunCommand(fmt.Sprintf("echo 'Zsh completion generation failed: %s' | sudo tee -a /var/log/nexus-install.log > /dev/null", strings.ReplaceAll(err.Error(), "'", "'\\''")))
	}

	// 3. Fish Completion
	if fishScript, err := RunCommand("/usr/local/bin/nexus completion fish"); err == nil && len(strings.TrimSpace(fishScript)) > 100 {
		tmpFile := "/tmp/nexus-completion-fish"
		if err := os.WriteFile(tmpFile, []byte(fishScript), 0644); err == nil {
			if _, err := RunCommand("sudo mkdir -p /usr/share/fish/vendor_completions.d"); err == nil {
				if _, err := RunCommand(fmt.Sprintf("sudo mv %s /usr/share/fish/vendor_completions.d/nexus.fish && sudo chmod 644 /usr/share/fish/vendor_completions.d/nexus.fish", tmpFile)); err == nil {
					summary = append(summary, "Fish (system-wide)")
				}
			}
			os.Remove(tmpFile)
		}
	} else if err != nil {
		RunCommand(fmt.Sprintf("echo 'Fish completion generation failed: %s' | sudo tee -a /var/log/nexus-install.log > /dev/null", strings.ReplaceAll(err.Error(), "'", "'\\''")))
	}

	if len(summary) > 0 {
		return fmt.Sprintf("Shell completions installed system-wide: %s", strings.Join(summary, ", ")), nil
	}

	return "No shell completions were installed (framework directories missing or generation failed)", nil
}

// SetupNetworkPolicies applies ResourceQuota/LimitRange and the appropriate
// NetworkPolicies to the K3s cluster.
func SetupNetworkPolicies(mode, namespace string) (string, error) {
	quotaYAML := fmt.Sprintf(`apiVersion: v1
kind: LimitRange
metadata:
  name: nexus-default-limits
  namespace: %s
  labels:
    managed-by: nexus
spec:
  limits:
    - type: Container
      default:
        cpu: "500m"
        memory: "512Mi"
      defaultRequest:
        cpu: "100m"
        memory: "128Mi"
      max:
        cpu: "2"
        memory: "2Gi"
---
apiVersion: v1
kind: ResourceQuota
metadata:
  name: nexus-challenges-quota
  namespace: %s
  labels:
    managed-by: nexus
spec:
  hard:
    pods: "250"`, namespace, namespace)

	var yaml string
	if mode == "prod" {
		yaml = fmt.Sprintf(`apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: nexus-prod-isolate
  namespace: %s
  labels:
    managed-by: nexus
    mode: prod
spec:
  podSelector:
    matchLabels:
      app: nexus-challenge
  ingress:
    - from:
        - ipBlock:
            cidr: 10.8.0.0/22
  egress:
    - to:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: kube-system
          podSelector:
            matchLabels:
              k8s-app: kube-dns
      ports:
        - protocol: UDP
          port: 53
        - protocol: TCP
          port: 53
  policyTypes:
    - Ingress
    - Egress
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: nexus-env-internet
  namespace: %s
  labels:
    managed-by: nexus
spec:
  podSelector:
    matchLabels:
      app: nexus-challenge
      nexus-role: env
  egress:
    - to:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: kube-system
          podSelector:
            matchLabels:
              k8s-app: kube-dns
      ports:
        - protocol: UDP
          port: 53
        - protocol: TCP
          port: 53
    - to:
        - ipBlock:
            cidr: 0.0.0.0/0
            except:
              - 10.0.0.0/8
              - 172.16.0.0/12
              - 192.168.0.0/16
              - 169.254.0.0/16
      ports:
        - protocol: TCP
        - protocol: UDP
  policyTypes:
    - Egress
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: nexus-challenge-internet
  namespace: %s
  labels:
    managed-by: nexus
spec:
  podSelector:
    matchLabels:
      app: nexus-challenge
      nexus-internet: "true"
  egress:
    - {}
  policyTypes:
    - Egress`, namespace, namespace, namespace)
	} else {
		yaml = fmt.Sprintf(`apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: nexus-dev-allow-all
  namespace: %s
  labels:
    managed-by: nexus
    mode: dev
spec:
  podSelector: {}
  ingress:
    - {}
  egress:
    - {}
  policyTypes:
    - Ingress
    - Egress`, namespace)
	}

	cmd := fmt.Sprintf("sudo k3s kubectl apply -f - <<'EOF'\n%s\n---\n%s\nEOF", quotaYAML, yaml)
	out, err := RunCommand(cmd)
	if err != nil {
		return "", fmt.Errorf("failed to apply network policy: %w", err)
	}

	return fmt.Sprintf("Applied %s network policy to namespace %s:\n%s", mode, namespace, out), nil
}
