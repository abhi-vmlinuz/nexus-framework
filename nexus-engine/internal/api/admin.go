package api

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/controller"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/state"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// ─── Admin handler ────────────────────────────────────────────────────────────

type adminHandler struct{ d Deps }

func newAdminHandler(d Deps) *adminHandler { return &adminHandler{d: d} }

func (h *adminHandler) Sessions(c *gin.Context) {
	sessions, err := h.d.Store.ListAllSessions()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	filterType := strings.TrimSpace(c.Query("type"))
	if filterType == "env" || filterType == "challenge" {
		filtered := make([]state.Session, 0, len(sessions))
		for _, s := range sessions {
			isEnv := s.ChallengeID == ""
			if (filterType == "env" && isEnv) || (filterType == "challenge" && !isEnv) {
				filtered = append(filtered, s)
			}
		}
		sessions = filtered
	}
	c.JSON(http.StatusOK, gin.H{"sessions": sessions, "count": len(sessions)})
}

func (h *adminHandler) Nodes(c *gin.Context) {
	if h.d.K8s == nil {
		c.JSON(http.StatusOK, gin.H{"pods": []any{}, "count": 0, "note": "k8s not connected"})
		return
	}
	pods, err := h.d.K8s.ListPods()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"pods": pods, "count": len(pods)})
}

func (h *adminHandler) ClusterHealth(c *gin.Context) {
	if err := h.d.Store.Ping(); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"status": "degraded",
			"redis":  "unreachable",
			"error":  err.Error(),
		})
		return
	}
	agentStatus := "not_configured"
	if h.d.NodeAgent != nil {
		resp, err := h.d.NodeAgent.Health(c.Request.Context())
		if err != nil {
			agentStatus = "unreachable"
		} else if resp.Healthy {
			agentStatus = "healthy"
		} else {
			agentStatus = "degraded"
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"status":     "healthy",
		"redis":      "ok",
		"node_agent": agentStatus,
		"mode":       h.d.Cfg.Mode,
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
	})
}

func (h *adminHandler) Config(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"mode": h.d.Cfg.Mode,
		"registry": gin.H{
			"url":       h.d.Cfg.Registry.URL,
			"auth_type": h.d.Cfg.Registry.AuthType,
			"username":  h.d.Cfg.Registry.Username,
		},
		"node_agent": gin.H{
			"addr":     h.d.Cfg.NodeAgent.Addr,
			"insecure": h.d.Cfg.NodeAgent.Insecure,
		},
		"k3s_namespace": h.d.Cfg.K3sNamespace,
		"reconciler": gin.H{
			"reconcile_interval": h.d.Cfg.Reconciler.Interval.String(),
			"max_workers":        h.d.Cfg.Reconciler.MaxWorkers,
		},
		"session": gin.H{
			"default_ttl_minutes":   h.d.Cfg.GetDefaultTTLMinutes(),
			"max_sessions_per_user": h.d.Cfg.GetMaxPerUser(),
			"max_global_sessions":   h.d.Cfg.GetMaxGlobalSessions(),
			"spawns_paused":         h.d.Cfg.IsSpawnsPaused(),
		},
		"challenge": gin.H{
			"default_cpu_limit":    h.d.Cfg.Challenge.DefaultCPULimit,
			"default_memory_limit": h.d.Cfg.Challenge.DefaultMemoryLimit,
		},
		"env": gin.H{
			"image":         h.d.Cfg.GetEnvImage(),
			"ttl_minutes":   h.d.Cfg.GetEnvTTLMinutes(),
			"artifact_root": h.d.Cfg.GetArtifactRoot(),
		},
	})
}

type UpdateConfigRequest struct {
	DefaultCPULimit    *string `json:"default_cpu_limit,omitempty"`
	DefaultMemoryLimit *string `json:"default_memory_limit,omitempty"`
	DefaultTTLMinutes  *int    `json:"default_ttl_minutes,omitempty"`
	MaxSessionsPerUser *int    `json:"max_sessions_per_user,omitempty"`
	MaxGlobalSessions  *int    `json:"max_global_sessions,omitempty"`
	SpawnsPaused       *bool   `json:"spawns_paused,omitempty"`
	MaxWorkers         *int    `json:"max_workers,omitempty"`
	EnvTTLMinutes      *int    `json:"env_ttl_minutes,omitempty"`
	EnvImage           *string `json:"env_image,omitempty"`
}

func (h *adminHandler) UpdateConfig(c *gin.Context) {
	var req UpdateConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if req.DefaultCPULimit != nil {
		h.d.Cfg.SetDefaultCPULimit(*req.DefaultCPULimit)
	}
	if req.DefaultMemoryLimit != nil {
		h.d.Cfg.SetDefaultMemoryLimit(*req.DefaultMemoryLimit)
	}
	if req.DefaultTTLMinutes != nil {
		h.d.Cfg.SetDefaultTTLMinutes(*req.DefaultTTLMinutes)
	}
	if req.MaxSessionsPerUser != nil {
		h.d.Cfg.SetMaxPerUser(*req.MaxSessionsPerUser)
	}
	if req.MaxGlobalSessions != nil {
		h.d.Cfg.SetMaxGlobalSessions(*req.MaxGlobalSessions)
	}
	if req.SpawnsPaused != nil {
		h.d.Cfg.SetSpawnsPaused(*req.SpawnsPaused)
	}
	if req.MaxWorkers != nil {
		h.d.Cfg.SetMaxWorkers(*req.MaxWorkers)
	}
	if req.EnvTTLMinutes != nil {
		h.d.Cfg.SetEnvTTLMinutes(*req.EnvTTLMinutes)
	}
	if req.EnvImage != nil {
		h.d.Cfg.SetEnvImage(*req.EnvImage)
	}

	// Persist to disk (in dev mode, warn if /etc/nexus/engine.env is absent/unwritable).
	if err := h.d.Cfg.SaveToFile(h.d.Cfg.GetConfigPath()); err != nil {
		if h.d.Cfg.IsProd() {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to persist config: " + err.Error()})
			return
		}
		log.Printf("[ADMIN] config persisted in memory only (dev SaveToFile skipped: %v)", err)
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Config updated successfully.",
		"config": gin.H{
			"default_cpu_limit":    h.d.Cfg.GetDefaultCPULimit(),
			"default_memory_limit": h.d.Cfg.GetDefaultMemoryLimit(),
			"default_ttl_minutes":  h.d.Cfg.GetDefaultTTLMinutes(),
			"max_per_user":         h.d.Cfg.GetMaxPerUser(),
			"max_workers":          h.d.Cfg.GetMaxWorkers(),
			"env_ttl_minutes":      h.d.Cfg.GetEnvTTLMinutes(),
			"env_image":            h.d.Cfg.GetEnvImage(),
		},
	})
}

// validURLRe matches http:// or https:// URLs.
var validURLRe = regexp.MustCompile(`^https?://[a-zA-Z0-9][a-zA-Z0-9._:/@-]*$`)

// validUsernameRe allows alphanumeric, underscores, hyphens, dots, and @.
var validUsernameRe = regexp.MustCompile(`^[a-zA-Z0-9._@-]+$`)

func (h *adminHandler) UpdateRegistry(c *gin.Context) {
	var req struct {
		URL      string `json:"url" binding:"required"`
		AuthType string `json:"auth_type" binding:"required"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Input validation to prevent injection.
	if !validURLRe.MatchString(req.URL) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid registry URL: must start with http:// or https://"})
		return
	}
	if req.Username != "" && !validUsernameRe.MatchString(req.Username) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid username: only alphanumeric, ., _, @, - allowed"})
		return
	}

	// 1. Update in-memory config (thread-safe via mutex).
	h.d.Cfg.SetRegistryURL(req.URL)
	h.d.Cfg.SetRegistryAuth(req.AuthType, req.Username, req.Password)

	// 2. Persist to file
	configDir := "/etc/nexus"
	configPath := configDir + "/engine.env"
	if err := os.MkdirAll(configDir, 0755); err != nil {
		log.Printf("failed to create config dir: %v", err)
	} else {
		if err := h.d.Cfg.SaveToFile(configPath); err != nil {
			log.Printf("failed to save config to file: %v", err)
		}
	}

	// 3. Perform nerdctl login if needed (no shell — safe from injection)
	if req.AuthType != "none" && req.Username != "" && req.Password != "" {
		cmd := exec.Command("nerdctl", "login", req.URL, "-u", req.Username, "--password-stdin")
		cmd.Stdin = strings.NewReader(req.Password)
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		if err := cmd.Run(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error":   "REGISTRY_LOGIN_FAILED",
				"message": err.Error(),
				"output":  out.String(),
			})
			return
		}

		// 3. Ensure K8s secret exists
		if h.d.K8s != nil {
			secretName := "nexus-pull-secret"
			if err := h.d.K8s.EnsureImagePullSecret(secretName, req.URL, req.Username, req.Password); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{
					"error":   "K8S_SECRET_CREATE_FAILED",
					"message": err.Error(),
				})
				return
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "registry configuration updated",
		"url":     req.URL,
		"status":  "active",
	})
}

func (h *adminHandler) TriggerReconcile(c *gin.Context) {
	sessions, err := h.d.Store.ListActiveSessions()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, sess := range sessions {
		h.d.Controller.Touch(sess.ID, "manual_reconcile")
	}
	c.JSON(http.StatusOK, gin.H{
		"message":   "reconcile triggered",
		"sessions":  len(sessions),
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
}

// ─── Debug handler ────────────────────────────────────────────────────────────

type debugHandler struct{ d Deps }

func newDebugHandler(d Deps) *debugHandler { return &debugHandler{d: d} }

func (h *debugHandler) System(c *gin.Context) {
	sessions, _ := h.d.Store.ListAllSessions()
	podsCount := 0
	if h.d.K8s != nil {
		if pods, err := h.d.K8s.ListPods(); err == nil {
			podsCount = len(pods)
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"sessions_total": len(sessions),
		"pods_total":     podsCount,
		"mode":           h.d.Cfg.Mode,
		"registry":       h.d.Cfg.Registry.URL,
		"timestamp":      time.Now().UTC().Format(time.RFC3339),
	})
}

func (h *debugHandler) Controller(c *gin.Context) {
	stats := h.d.Controller.Stats()
	c.JSON(http.StatusOK, stats)
}

// ─── Metrics handler ──────────────────────────────────────────────────────────

func metricsHandler() gin.HandlerFunc {
	h := promhttp.Handler()
	return func(c *gin.Context) {
		h.ServeHTTP(c.Writer, c.Request)
	}
}

// ─── Atomic Session / Pod / VPN Admin Ops ────────────────────────────────────

func (h *adminHandler) killMatchingSessions(match func(state.Session) bool) ([]string, error) {
	sessions, err := h.d.Store.ListActiveSessions()
	if err != nil {
		return nil, err
	}
	killed := make([]string, 0)
	for _, sess := range sessions {
		if match(sess) {
			terminateSessionRecord(h.d, sess)
			killed = append(killed, sess.ID)
		}
	}
	return killed, nil
}

func (h *adminHandler) KillSessionsByUser(c *gin.Context) {
	userID := strings.TrimSpace(c.Param("user_id"))
	if userID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user_id required"})
		return
	}
	killed, err := h.killMatchingSessions(func(s state.Session) bool { return s.UserID == userID })
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"user_id": userID, "terminated": killed, "count": len(killed)})
}

func (h *adminHandler) KillSessionsByChallenge(c *gin.Context) {
	challengeID := strings.TrimSpace(c.Param("challenge_id"))
	if challengeID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "challenge_id required"})
		return
	}
	killed, err := h.killMatchingSessions(func(s state.Session) bool { return s.ChallengeID == challengeID })
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"challenge_id": challengeID, "terminated": killed, "count": len(killed)})
}

func (h *adminHandler) PurgeAllSessions(c *gin.Context) {
	var body struct {
		Confirm string `json:"confirm"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Confirm != "PURGE" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "confirmation required: {\"confirm\":\"PURGE\"}"})
		return
	}
	killed, err := h.killMatchingSessions(func(state.Session) bool { return true })
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"terminated": killed, "count": len(killed)})
}

func (h *adminHandler) GetPodLogs(c *gin.Context) {
	if h.d.K8s == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "k8s not connected"})
		return
	}
	podName := strings.TrimSpace(c.Param("name"))
	tail, _ := strconv.ParseInt(c.DefaultQuery("tail", "100"), 10, 64)
	logs, err := h.d.K8s.GetPodLogs(podName, tail)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"pod": podName, "logs": logs})
}

func (h *adminHandler) DeleteOrphanPod(c *gin.Context) {
	if h.d.K8s == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "k8s not connected"})
		return
	}
	podName := strings.TrimSpace(c.Param("name"))
	if err := h.d.K8s.DeletePodByName(podName); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"pod": podName, "status": "deleted"})
}

func (h *adminHandler) RevokeUserVPN(c *gin.Context) {
	userID := strings.TrimSpace(c.Param("user_id"))
	if userID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user_id required"})
		return
	}
	cfg, err := h.d.Store.GetVPNConfig(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if cfg != nil && h.d.NodeAgent != nil {
		ctx := context.Background()
		if err := h.d.NodeAgent.RevokeWireGuardPeer(ctx, userID, cfg.PublicKey); err != nil {
			log.Printf("[ADMIN-VPN] RevokeWireGuardPeer(%s) warning: %v", userID, err)
		}
		if err := h.d.NodeAgent.RevokeUserIsolation(ctx, userID, cfg.VPNip); err != nil {
			log.Printf("[ADMIN-VPN] RevokeUserIsolation(%s) warning: %v", userID, err)
		}
	}
	if err := h.d.Store.DeleteVPNConfig(userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if cfg != nil {
		metricVPNIPsUsed.Dec()
	}
	c.JSON(http.StatusOK, gin.H{"user_id": userID, "revoked": cfg != nil})
}

func (h *adminHandler) ResyncUserVPN(c *gin.Context) {
	userID := strings.TrimSpace(c.Param("user_id"))
	if userID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user_id required"})
		return
	}
	if h.d.NodeAgent == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "node agent not configured"})
		return
	}
	cfg, err := h.d.Store.GetVPNConfig(userID)
	if err != nil || cfg == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "no VPN config for user"})
		return
	}
	ctx := context.Background()
	if err := h.d.NodeAgent.EnsureWireGuardPeer(ctx, userID, cfg.PublicKey, cfg.VPNip); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if err := h.d.NodeAgent.EnsureUserIsolation(ctx, userID, cfg.VPNip); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	sessions, _ := h.d.Store.ListActiveSessions()
	synced := 0
	for _, s := range sessions {
		if s.UserID == userID && s.PodIP != "" {
			if err := h.d.NodeAgent.GrantPodAccess(ctx, userID, s.PodIP); err != nil {
				log.Printf("[ADMIN-VPN] GrantPodAccess(%s, %s) warning: %v", userID, s.PodIP, err)
			} else {
				synced++
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"user_id": userID, "vpn_ip": cfg.VPNip, "pod_ips_synced": synced})
}

func (h *adminHandler) ReconcileVPN(c *gin.Context) {
	if h.d.NodeAgent == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "node agent not configured"})
		return
	}
	controller.ReconcileVPNPeers(c.Request.Context(), h.d.Store, h.d.NodeAgent)
	c.JSON(http.StatusOK, gin.H{"status": "reconciled"})
}

// ─── Helpers ──────────────────────────────────────────────────────────────────

// sanitizeName converts a display name to a safe identifier component.
func sanitizeName(name string) string {
	r := strings.ToLower(name)
	r = strings.ReplaceAll(r, " ", "-")
	r = strings.ReplaceAll(r, "_", "-")
	var b strings.Builder
	for _, c := range r {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			b.WriteRune(c)
		}
	}
	result := strings.Trim(b.String(), "-")
	if result == "" {
		return "challenge"
	}
	return result
}
