// Package api registers all HTTP routes for nexus-engine.
package api

import (
	"net/http"
	"time"

	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/config"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/controller"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/k8s"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/nodeagent"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/registry"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/state"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/telemetry"
	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

// Deps bundles all handler dependencies.
type Deps struct {
	Store      *state.Store
	K8s        *k8s.Client
	NodeAgent  *nodeagent.Client // may be nil in dev mode
	Builder    *registry.Builder
	Controller *controller.Controller
	Cfg        *config.Config
	Telemetry  *telemetry.Logger // may be nil; events skipped then
	// Backend is the web-app mode of the session terminal, active when
	// Cfg.GetWSProxyAddr() is set. Zero value = direct PTY mode.
	Backend WSBackend
}

// Register wires all HTTP routes onto the gin engine.
func Register(r *gin.Engine, d Deps) {
	// Rate limiting middleware — 10 requests/sec per process (global).
	r.Use(RateLimit(10))

	// Health — deliberately unauthenticated so load balancers and the
	// installer can probe liveness without credentials.
	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":    "healthy",
			"service":   "nexus-engine",
			"mode":      d.Cfg.Mode,
			"timestamp": time.Now().UTC().Format(time.RFC3339),
		})
	})

	// Auth middleware — applies to every route registered below. /metrics is
	// registered after it so node, WireGuard, and session metrics are not
	// world-readable on a port bound to all interfaces.
	r.Use(RequireAPIKey(d.Cfg))

	// Metrics (prometheus). Prometheus authenticates with a bearer token.
	r.GET("/metrics", metricsHandler())

	// Debug endpoints
	dbg := r.Group("/debug")
	{
		dbg.GET("/system", newDebugHandler(d).System)
		dbg.GET("/controller", newDebugHandler(d).Controller)
	}

	v1 := r.Group("/api/v1")
	{
		// Challenge management
		ch := newChallengeHandler(d)
		v1.POST("/challenges", ch.Create)
		v1.GET("/challenges", ch.List)
		v1.GET("/challenges/:id", ch.Get)
		v1.DELETE("/challenges/:id", ch.Delete)
		v1.POST("/challenges/:id/rebuild", ch.Rebuild)
		v1.GET("/challenges/:id/build-logs", ch.BuildLogs)

		// Session management
		sh := newSessionHandler(d)
		v1.POST("/sessions", sh.Create)
		v1.POST("/sessions/env", sh.CreateEnv)
		v1.GET("/sessions", sh.List)
		v1.GET("/sessions/:id", sh.Get)
		v1.DELETE("/sessions/:id", sh.Terminate)
		v1.POST("/sessions/:id/extend", sh.Extend)

		// Session interactive terminal (WebSocket PTY)
		th := newTerminalHandler(d)
		v1.GET("/sessions/:id/terminal", th.Connect)

		// Session workspace file sync & execution
		fh := newFileHandler(d)
		v1.PUT("/sessions/:id/files", fh.WriteFile)
		v1.GET("/sessions/:id/files/:filename", fh.ReadFile)
		v1.POST("/sessions/:id/exec", fh.Exec)

		// Admin / operator endpoints
		admin := v1.Group("/admin")
		h := newAdminHandler(d)
		admin.GET("/sessions", h.Sessions)
		admin.DELETE("/sessions/by-user/:user_id", h.KillSessionsByUser)
		admin.DELETE("/sessions/by-challenge/:challenge_id", h.KillSessionsByChallenge)
		admin.POST("/sessions/purge-all", h.PurgeAllSessions)
		admin.GET("/nodes", h.Nodes)
		admin.GET("/cluster/health", h.ClusterHealth)
		admin.GET("/config", h.Config)
		admin.PUT("/config", h.UpdateConfig)
		admin.PUT("/registry", h.UpdateRegistry)
		admin.POST("/reconcile", h.TriggerReconcile)

		// Cluster visibility & pod troubleshooting
		admin.GET("/cluster/pods", h.GetClusterPods)
		admin.GET("/cluster/pods/:name/logs", h.GetPodLogs)
		admin.DELETE("/cluster/pods/:name", h.DeleteOrphanPod)
		admin.GET("/cluster/nodes", h.GetClusterNodes)
		admin.GET("/cluster/images", h.GetClusterImages)
		admin.GET("/cluster/network-policies", h.GetNetworkPolicies)
		admin.GET("/cluster/quotas", h.GetQuotas)
		admin.PUT("/cluster/quotas/:name", h.UpdateQuota)
		admin.PUT("/cluster/limitrange/:name", h.UpdateLimitRange)

		// Admin VPN lifecycle & isolation sync
		admin.DELETE("/vpn/:user_id", h.RevokeUserVPN)
		admin.POST("/vpn/:user_id/resync", h.ResyncUserVPN)
		admin.POST("/vpn/reconcile", h.ReconcileVPN)

		// Registry visibility
		admin.GET("/registry/images", h.GetRegistryImages)
		admin.GET("/registry/stats", h.GetRegistryStats)
		admin.GET("/registry/pulls", h.GetRegistryPulls)

		// Telemetry export (JSON/CSV for pitch report)
		admin.GET("/telemetry/export", h.TelemetryExport)

		// VPN config (WireGuard peer provisioning)
		vh := newVPNHandler(d)
		v1.GET("/vpn/config", vh.Config)
		v1.GET("/vpn/status", vh.Status)
		v1.POST("/vpn/regenerate", vh.Regenerate)
	}
}

// RateLimit returns a gin middleware that limits write requests (POST/PUT/DELETE/PATCH)
// to rps per second using a token-bucket rate limiter. Read requests (GET/HEAD) are
// unlimited since they are cheap and the TUI polls every 2 seconds.
func RateLimit(rps float64) gin.HandlerFunc {
	limiter := rate.NewLimiter(rate.Limit(rps), 10)
	return func(c *gin.Context) {
		// Only rate limit write operations
		switch c.Request.Method {
		case "POST", "PUT", "DELETE", "PATCH":
			if !limiter.Allow() {
				c.AbortWithStatusJSON(429, gin.H{"error": "rate limit exceeded"})
				return
			}
		}
		c.Next()
	}
}
