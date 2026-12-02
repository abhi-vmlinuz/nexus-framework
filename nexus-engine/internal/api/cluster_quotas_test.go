package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/api"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/config"
	"github.com/gin-gonic/gin"
)

// adminTestConfig is a dev-mode config with a temp persistence path, so a
// config write in a test can never touch /etc/nexus/engine.env.
func adminTestConfig(t *testing.T) *config.Config {
	t.Helper()
	return &config.Config{
		Mode: "dev",
		Port: "8081",
		Session: config.SessionConfig{
			DefaultTTLMinutes: 60,
		},
		Env: config.EnvConfig{
			Image:        "test-env:latest",
			TTLMinutes:   60,
			ArtifactRoot: t.TempDir(),
		},
		Challenge: config.ChallengeConfig{
			DefaultCPULimit:    "0.5",
			DefaultMemoryLimit: "256Mi",
		},
		Registry:   config.RegistryConfig{URL: "localhost:5000"},
		ConfigPath: filepath.Join(t.TempDir(), "engine.env"),
	}
}

func adminRouter(t *testing.T, cfg *config.Config) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// K8s and Store are nil: every case below must be decided before either is
	// touched.
	api.Register(r, api.Deps{Cfg: cfg})
	return r
}

func doReq(t *testing.T, r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestQuotasReadableWithoutCluster(t *testing.T) {
	r := adminRouter(t, adminTestConfig(t))
	w := doReq(t, r, http.MethodGet, "/api/v1/admin/cluster/quotas", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Quotas      []any `json:"quotas"`
		LimitRanges []any `json:"limit_ranges"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Quotas) != 0 || len(body.LimitRanges) != 0 {
		t.Errorf("want empty lists without a cluster, got %+v", body)
	}
}

func TestUpdateQuotaRejectsBadQuantity(t *testing.T) {
	r := adminRouter(t, adminTestConfig(t))
	w := doReq(t, r, http.MethodPut, "/api/v1/admin/cluster/quotas/nexus-quota",
		map[string]any{"hard": map[string]string{"pods": "not-a-number"}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400 for an invalid quantity, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpdateQuotaRejectsEmptyHard(t *testing.T) {
	r := adminRouter(t, adminTestConfig(t))
	w := doReq(t, r, http.MethodPut, "/api/v1/admin/cluster/quotas/nexus-quota",
		map[string]any{"hard": map[string]string{}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400 for empty hard, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpdateQuotaWithoutClusterIs503(t *testing.T) {
	r := adminRouter(t, adminTestConfig(t))
	w := doReq(t, r, http.MethodPut, "/api/v1/admin/cluster/quotas/nexus-quota",
		map[string]any{"hard": map[string]string{"pods": "250"}})
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503 without a k8s client, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpdateLimitRangeRejectsBadQuantity(t *testing.T) {
	r := adminRouter(t, adminTestConfig(t))
	w := doReq(t, r, http.MethodPut, "/api/v1/admin/cluster/limitrange/nexus-limits",
		map[string]any{"default_memory": "lots"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400 for an invalid quantity, got %d: %s", w.Code, w.Body.String())
	}
}

func TestConfigExposesAndUpdatesEnvSettings(t *testing.T) {
	cfg := adminTestConfig(t)
	r := adminRouter(t, cfg)

	w := doReq(t, r, http.MethodGet, "/api/v1/admin/config", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("get config: %d %s", w.Code, w.Body.String())
	}
	var got struct {
		Env struct {
			Image     string `json:"image"`
			TTL       int    `json:"ttl_minutes"`
			MountRoot string `json:"artifact_root"`
		} `json:"env"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Env.Image != "test-env:latest" || got.Env.TTL != 60 {
		t.Errorf("env config not exposed: %+v", got.Env)
	}

	w = doReq(t, r, http.MethodPut, "/api/v1/admin/config",
		map[string]any{"env_ttl_minutes": 90, "env_image": "new-env:1"})
	if w.Code != http.StatusOK {
		t.Fatalf("update config: %d %s", w.Code, w.Body.String())
	}
	if cfg.GetEnvTTLMinutes() != 90 {
		t.Errorf("env ttl = %d, want 90", cfg.GetEnvTTLMinutes())
	}
	if cfg.GetEnvImage() != "new-env:1" {
		t.Errorf("env image = %q, want new-env:1", cfg.GetEnvImage())
	}
}
