// Package config loads nexus-engine configuration from environment variables.
// All settings have sensible defaults for local dev use.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config holds all runtime configuration for nexus-engine.
type Config struct {
	mu sync.RWMutex

	// Mode is "dev" or "prod". Affects network policies and mTLS enforcement.
	Mode string

	// Port is the HTTP API listen port.
	Port string

	// RedisURL is the Redis connection string (e.g. redis://localhost:6379).
	RedisURL string

	// K3sNamespace is the Kubernetes namespace for challenge pods.
	K3sNamespace string

	// Registry holds container registry configuration.
	Registry RegistryConfig

	// NodeAgent holds the node agent gRPC configuration.
	NodeAgent NodeAgentConfig

	// Reconciler holds reconciliation loop configuration.
	Reconciler ReconcilerConfig

	// Session holds session lifecycle configuration.
	Session SessionConfig

	// Challenge holds challenge-specific default settings.
	Challenge ChallengeConfig

	// Env holds settings for environment pods — the browser AttackBox.
	Env EnvConfig

	// AllowedBuildPaths is a list of filesystem prefixes that user-supplied
	// build paths (Dockerfile, compose) must reside under. Prevents path
	// traversal attacks (e.g. /etc/shadow). Set via NEXUS_ALLOWED_BUILD_PATHS.
	AllowedBuildPaths []string

	// WireGuard holds VPN endpoint configuration.
	WireGuard WireGuardConfig

	// APIKey is the shared secret for authenticating API requests.
	// When empty, authentication is disabled (dev mode).
	APIKey string

	// ConfigPath is where admin config changes are persisted.
	// Set via NEXUS_CONFIG_PATH (default /etc/nexus/engine.env).
	ConfigPath string

	// WSProxyAddr, when set, turns the engine into web-app mode: the session
	// terminal endpoint proxies to another engine at this address (e.g.
	// wss://nexus.example.com or ws://127.0.0.1:8082).
	// Set via NEXUS_WS_PROXY_ADDR.
	WSProxyAddr string
}

// EnvConfig holds settings for environment pods: the browser AttackBox a
// participant works in, as opposed to a challenge they attack.
type EnvConfig struct {
	// Image is the container image for an environment pod.
	// Set via NEXUS_ENV_IMAGE.
	Image string

	// TTLMinutes is how long an environment pod lives.
	// Set via NEXUS_ENV_TTL_MINUTES.
	TTLMinutes int

	// ArtifactRoot is the host directory holding per-challenge artefact
	// directories. A request may only mount a subdirectory of this root, so a
	// compromised caller cannot mount /etc into a pod.
	// Set via NEXUS_ARTIFACT_ROOT.
	ArtifactRoot string
}

// WireGuardConfig holds WireGuard server settings used when generating peer configs.
type WireGuardConfig struct {
	// Endpoint is the public host:port of the WireGuard server (e.g. 13.233.126.78:51820).
	// Set via NEXUS_WG_ENDPOINT environment variable.
	Endpoint string
}

// ChallengeConfig holds default settings for challenges.
type ChallengeConfig struct {
	// DefaultCPULimit is the fallback CPU limit (e.g. 500m).
	DefaultCPULimit string

	// DefaultMemoryLimit is the fallback memory limit (e.g. 256Mi).
	DefaultMemoryLimit string
}

// RegistryConfig holds container registry settings.
type RegistryConfig struct {
	// URL is the registry base URL (e.g. localhost:5000, ghcr.io).
	URL string

	// AuthType is one of: none, basic, ghcr, awsecr.
	AuthType string

	// Username for basic/ghcr auth.
	Username string

	// Password or token for basic/ghcr auth.
	Password string

	// AWS ECR fields.
	AWSAccount   string
	AWSRegion    string
	AWSAccessKey string
	AWSSecretKey string
}

// NodeAgentConfig holds gRPC connection settings for nexus-node-agent.
type NodeAgentConfig struct {
	// Addr is the gRPC address of the node agent (e.g. localhost:50051).
	Addr string

	// Insecure disables mTLS — only allowed in dev mode.
	Insecure bool

	// TLS certificate paths (used in prod mode).
	TLSCert string
	TLSKey  string
	TLSCA   string
}

// ReconcilerConfig holds reconciliation loop settings.
type ReconcilerConfig struct {
	// Interval is the base reconciliation period (jitter ±20% applied).
	Interval time.Duration

	// MaxWorkers is the size of the worker pool.
	MaxWorkers int

	// RetryBackoff is the initial retry delay on failure.
	RetryBackoff time.Duration
}

// SessionConfig holds session lifecycle settings.
type SessionConfig struct {
	// DefaultTTLMinutes is the default session lifetime.
	DefaultTTLMinutes int

	// MaxPerUser is the maximum concurrent sessions per user_id.
	// 0 means unlimited.
	MaxPerUser int

	// MaxGlobalSessions is the cluster-wide cap on concurrent active sessions.
	// 0 means unlimited. Set via NEXUS_MAX_SESSIONS.
	MaxGlobalSessions int

	// SpawnsPaused blocks new challenge/AttackBox session spawns when true.
	SpawnsPaused bool
}

// Load reads configuration from environment variables.
// All values have sensible defaults for local dev mode.
// SaveToFile writes the current configuration to an environment file.
func (c *Config) SaveToFile(path string) error {
	c.mu.RLock()
	defer c.mu.RUnlock()

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	if err := os.Chmod(path, 0600); err != nil {
		return fmt.Errorf("failed to set file permissions: %w", err)
	}

	// Write basic env vars
	fmt.Fprintf(f, "NEXUS_API_KEY=%s\n", c.APIKey)
	fmt.Fprintf(f, "NEXUS_MODE=%s\n", c.Mode)
	fmt.Fprintf(f, "NEXUS_PORT=%s\n", c.Port)
	fmt.Fprintf(f, "NEXUS_REDIS_URL=%s\n", c.RedisURL)
	fmt.Fprintf(f, "NEXUS_K3S_NAMESPACE=%s\n", c.K3sNamespace)

	// Registry
	fmt.Fprintf(f, "NEXUS_REGISTRY_URL=%s\n", c.Registry.URL)
	fmt.Fprintf(f, "NEXUS_REGISTRY_AUTH_TYPE=%s\n", c.Registry.AuthType)
	fmt.Fprintf(f, "NEXUS_REGISTRY_AUTH_USERNAME=%s\n", c.Registry.Username)
	fmt.Fprintf(f, "NEXUS_REGISTRY_AUTH_PASSWORD=%s\n", c.Registry.Password)

	// Node Agent
	fmt.Fprintf(f, "NEXUS_NODE_AGENT_ADDR=%s\n", c.NodeAgent.Addr)
	if c.NodeAgent.Insecure {
		fmt.Fprintf(f, "NEXUS_NODE_AGENT_INSECURE=true\n")
	} else {
		fmt.Fprintf(f, "NEXUS_NODE_AGENT_INSECURE=false\n")
	}

	// Soft Config
	fmt.Fprintf(f, "NEXUS_DEFAULT_CPU_LIMIT=%s\n", c.Challenge.DefaultCPULimit)
	fmt.Fprintf(f, "NEXUS_DEFAULT_MEMORY_LIMIT=%s\n", c.Challenge.DefaultMemoryLimit)
	fmt.Fprintf(f, "NEXUS_DEFAULT_SESSION_TTL_MINUTES=%d\n", c.Session.DefaultTTLMinutes)
	fmt.Fprintf(f, "NEXUS_MAX_SESSIONS_PER_USER=%d\n", c.Session.MaxPerUser)
	fmt.Fprintf(f, "NEXUS_MAX_SESSIONS=%d\n", c.Session.MaxGlobalSessions)
	fmt.Fprintf(f, "NEXUS_MAX_WORKERS=%d\n", c.Reconciler.MaxWorkers)
	fmt.Fprintf(f, "NEXUS_ENV_IMAGE=%s\n", c.Env.Image)
	fmt.Fprintf(f, "NEXUS_ENV_TTL_MINUTES=%d\n", c.Env.TTLMinutes)
	fmt.Fprintf(f, "NEXUS_ARTIFACT_ROOT=%s\n", c.Env.ArtifactRoot)

	return nil
}

func Load() (*Config, error) {
	mode := getenv("NEXUS_MODE", "dev")
	if mode != "dev" && mode != "prod" {
		return nil, fmt.Errorf("NEXUS_MODE must be 'dev' or 'prod', got %q", mode)
	}

	reconcileInterval, err := parseDuration("NEXUS_RECONCILE_INTERVAL", 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("NEXUS_RECONCILE_INTERVAL: %w", err)
	}

	retryBackoff, err := parseDuration("NEXUS_RETRY_BACKOFF", 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("NEXUS_RETRY_BACKOFF: %w", err)
	}

	maxWorkers, err := parseInt("NEXUS_MAX_WORKERS", 5)
	if err != nil {
		return nil, fmt.Errorf("NEXUS_MAX_WORKERS: %w", err)
	}

	defaultTTL, err := parseInt("NEXUS_DEFAULT_SESSION_TTL_MINUTES", 60)
	if err != nil {
		return nil, fmt.Errorf("NEXUS_DEFAULT_SESSION_TTL_MINUTES: %w", err)
	}

	envTTL, err := parseInt("NEXUS_ENV_TTL_MINUTES", 60)
	if err != nil {
		return nil, fmt.Errorf("NEXUS_ENV_TTL_MINUTES: %w", err)
	}

	maxPerUser, err := parseInt("NEXUS_MAX_SESSIONS_PER_USER", 0)
	if err != nil {
		return nil, fmt.Errorf("NEXUS_MAX_SESSIONS_PER_USER: %w", err)
	}

	maxGlobalSessions, err := parseInt("NEXUS_MAX_SESSIONS", 0)
	if err != nil {
		return nil, fmt.Errorf("NEXUS_MAX_SESSIONS: %w", err)
	}

	nodeAgentInsecure, err := parseBool("NEXUS_NODE_AGENT_INSECURE", mode == "dev")
	if err != nil {
		return nil, fmt.Errorf("NEXUS_NODE_AGENT_INSECURE: %w", err)
	}

	return &Config{
		Mode:         mode,
		Port:         getenv("NEXUS_PORT", "8081"),
		APIKey:       os.Getenv("NEXUS_API_KEY"),
		WSProxyAddr:  getenv("NEXUS_WS_PROXY_ADDR", ""),
		ConfigPath:   getenv("NEXUS_CONFIG_PATH", "/etc/nexus/engine.env"),
		RedisURL:     getenv("NEXUS_REDIS_URL", "redis://localhost:6379"),
		K3sNamespace: getenv("NEXUS_K3S_NAMESPACE", "nexus-challenges"),
		Registry: RegistryConfig{
			URL:          getenv("NEXUS_REGISTRY_URL", "localhost:5000"),
			AuthType:     getenv("NEXUS_REGISTRY_AUTH_TYPE", "none"),
			Username:     getenv("NEXUS_REGISTRY_AUTH_USERNAME", ""),
			Password:     getenv("NEXUS_REGISTRY_AUTH_PASSWORD", ""),
			AWSAccount:   getenv("NEXUS_REGISTRY_AUTH_AWS_ACCOUNT", ""),
			AWSRegion:    getenv("NEXUS_REGISTRY_AUTH_AWS_REGION", ""),
			AWSAccessKey: getenv("NEXUS_REGISTRY_AUTH_AWS_ACCESS_KEY", ""),
			AWSSecretKey: getenv("NEXUS_REGISTRY_AUTH_AWS_SECRET_KEY", ""),
		},
		NodeAgent: NodeAgentConfig{
			Addr:     getenv("NEXUS_NODE_AGENT_ADDR", "localhost:50051"),
			Insecure: nodeAgentInsecure,
			TLSCert:  getenv("NEXUS_NODE_AGENT_TLS_CERT", "/etc/nexus/agent-client.crt"),
			TLSKey:   getenv("NEXUS_NODE_AGENT_TLS_KEY", "/etc/nexus/agent-client.key"),
			TLSCA:    getenv("NEXUS_NODE_AGENT_TLS_CA", "/etc/nexus/ca.crt"),
		},
		Reconciler: ReconcilerConfig{
			Interval:     reconcileInterval,
			MaxWorkers:   maxWorkers,
			RetryBackoff: retryBackoff,
		},
		Session: SessionConfig{
			DefaultTTLMinutes: defaultTTL,
			MaxPerUser:        maxPerUser,
			MaxGlobalSessions: maxGlobalSessions,
		},
		Env: EnvConfig{
			Image:        getenv("NEXUS_ENV_IMAGE", "nexus-kali-slim:latest"),
			TTLMinutes:   envTTL,
			ArtifactRoot: getenv("NEXUS_ARTIFACT_ROOT", "/var/lib/nexus/artifacts"),
		},
		Challenge: ChallengeConfig{
			DefaultCPULimit:    getenv("NEXUS_DEFAULT_CPU_LIMIT", "0.5"),
			DefaultMemoryLimit: getenv("NEXUS_DEFAULT_MEMORY_LIMIT", "256Mi"),
		},
		WireGuard: WireGuardConfig{
			Endpoint: getenv("NEXUS_WG_ENDPOINT", ""),
		},
		AllowedBuildPaths: parsePaths(getenv("NEXUS_ALLOWED_BUILD_PATHS", "/opt/nexus/challenges,/tmp")),
	}, nil
}

// EnsureAPIKey guarantees the API is never served unauthenticated by
// accident. An empty NEXUS_API_KEY used to disable auth entirely, which
// silently exposed the engine on 0.0.0.0:8081 (found on nexus-vm, 2026-12-14).
// A missing key is generated and persisted to ConfigPath; in prod mode a
// config path that cannot be written is fatal.
func (c *Config) EnsureAPIKey() error {
	if c.APIKey != "" {
		return nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Errorf("generate API key: %w", err)
	}
	key := hex.EncodeToString(buf)
	if err := persistAPIKey(c.GetConfigPath(), key); err != nil {
		if c.IsProd() {
			return fmt.Errorf("no NEXUS_API_KEY and cannot persist one to %s: %w", c.GetConfigPath(), err)
		}
		log.Printf("[WARN] no NEXUS_API_KEY and cannot persist one (%v); API auth stays disabled in dev", err)
		return nil
	}
	c.APIKey = key
	log.Printf("generated NEXUS_API_KEY and saved it to %s", c.GetConfigPath())
	return nil
}

// persistAPIKey rewrites the env file with the given key, preserving every
// other line: the file also holds operator overrides the engine does not know.
func persistAPIKey(path, key string) error {
	existing, _ := os.ReadFile(path)
	var kept []string
	for _, line := range strings.Split(string(existing), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "NEXUS_API_KEY=") {
			continue
		}
		kept = append(kept, line)
	}
	content := strings.TrimRight(strings.Join(kept, "\n"), "\n")
	if content != "" {
		content += "\n"
	}
	content += "NEXUS_API_KEY=" + key + "\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o600)
}

// IsDev returns true when running in dev mode.
func (c *Config) IsDev() bool { return c.Mode == "dev" }

// IsProd returns true when running in prod mode.
func (c *Config) IsProd() bool { return c.Mode == "prod" }

// ListenAddr returns the full HTTP listen address.
func (c *Config) ListenAddr() string { return ":" + c.Port }

// --- Getters ---

func (c *Config) GetDefaultCPULimit() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Challenge.DefaultCPULimit
}

func (c *Config) GetDefaultMemoryLimit() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Challenge.DefaultMemoryLimit
}

func (c *Config) GetDefaultTTLMinutes() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Session.DefaultTTLMinutes
}

func (c *Config) GetEnvImage() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Env.Image
}

func (c *Config) GetEnvTTLMinutes() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.Env.TTLMinutes <= 0 {
		return 60
	}
	return c.Env.TTLMinutes
}

func (c *Config) GetArtifactRoot() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Env.ArtifactRoot
}

func (c *Config) GetConfigPath() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.ConfigPath == "" {
		return "/etc/nexus/engine.env"
	}
	return c.ConfigPath
}

func (c *Config) GetWSProxyAddr() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.WSProxyAddr
}

func (c *Config) GetMaxPerUser() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Session.MaxPerUser
}

func (c *Config) GetMaxGlobalSessions() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Session.MaxGlobalSessions
}

func (c *Config) GetMaxWorkers() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Reconciler.MaxWorkers
}

// --- Setters ---

func (c *Config) SetDefaultCPULimit(val string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Challenge.DefaultCPULimit = val
}

func (c *Config) SetDefaultMemoryLimit(val string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Challenge.DefaultMemoryLimit = val
}

func (c *Config) SetDefaultTTLMinutes(val int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Session.DefaultTTLMinutes = val
}

func (c *Config) SetEnvImage(val string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Env.Image = val
}

func (c *Config) SetEnvTTLMinutes(val int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if val > 0 {
		c.Env.TTLMinutes = val
	}
}

func (c *Config) SetMaxPerUser(val int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Session.MaxPerUser = val
}

func (c *Config) SetMaxGlobalSessions(val int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Session.MaxGlobalSessions = val
}

func (c *Config) IsSpawnsPaused() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Session.SpawnsPaused
}

func (c *Config) SetSpawnsPaused(paused bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Session.SpawnsPaused = paused
}

func (c *Config) SetMaxWorkers(val int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Reconciler.MaxWorkers = val
}

func (c *Config) SetRegistryURL(url string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Registry.URL = url
}

func (c *Config) SetRegistryAuth(authType, username, password string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Registry.AuthType = authType
	c.Registry.Username = username
	c.Registry.Password = password
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseInt(key string, fallback int) (int, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid value %q: %w", raw, err)
	}
	return n, nil
}

func parseBool(key string, fallback bool) (bool, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("invalid value %q: %w", raw, err)
	}
	return b, nil
}

func parsePaths(raw string) []string {
	var paths []string
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return []string{"/opt/nexus/challenges", "/tmp"}
	}
	return paths
}

func parseDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	// Support plain integers as seconds.
	if n, err := strconv.Atoi(raw); err == nil {
		return time.Duration(n) * time.Second, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid value %q: %w", raw, err)
	}
	return d, nil
}
