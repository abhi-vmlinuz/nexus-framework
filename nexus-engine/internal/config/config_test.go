package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureAPIKeyGeneratesAndPersists(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "engine.env")
	if err := os.WriteFile(path, []byte("NEXUS_MODE=prod\nNEXUS_API_KEY=\nNEXUS_WG_ENDPOINT=1.2.3.4:51820\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	c := &Config{Mode: "prod", ConfigPath: path}
	if err := c.EnsureAPIKey(); err != nil {
		t.Fatalf("EnsureAPIKey: %v", err)
	}
	if len(c.APIKey) != 64 {
		t.Fatalf("expected a 32-byte hex key, got %d chars", len(c.APIKey))
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.Contains(s, "NEXUS_API_KEY="+c.APIKey) {
		t.Fatalf("generated key not persisted: %q", s)
	}
	if strings.Count(s, "NEXUS_API_KEY=") != 1 {
		t.Fatalf("expected exactly one NEXUS_API_KEY line, got: %q", s)
	}
	if !strings.Contains(s, "NEXUS_WG_ENDPOINT=1.2.3.4:51820") {
		t.Fatalf("unmanaged setting was dropped: %q", s)
	}
	if info, err := os.Stat(path); err == nil && info.Mode().Perm() != 0o600 {
		t.Fatalf("engine.env mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestEnsureAPIKeyKeepsExistingKey(t *testing.T) {
	c := &Config{Mode: "prod", APIKey: "existing", ConfigPath: filepath.Join(t.TempDir(), "engine.env")}
	if err := c.EnsureAPIKey(); err != nil {
		t.Fatalf("EnsureAPIKey: %v", err)
	}
	if c.APIKey != "existing" {
		t.Fatalf("existing key was replaced: %q", c.APIKey)
	}
}

func TestEnsureAPIKeyCreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "engine.env")
	c := &Config{Mode: "prod", ConfigPath: path}
	if err := c.EnsureAPIKey(); err != nil {
		t.Fatalf("EnsureAPIKey: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("config file not created: %v", err)
	}
	if !strings.Contains(string(data), "NEXUS_API_KEY="+c.APIKey) {
		t.Fatalf("key not written: %q", string(data))
	}
}
