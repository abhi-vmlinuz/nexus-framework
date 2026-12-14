// Package state manages all persistent state for nexus-engine via Redis.
// Key schema:
//
//	session:<id>             → Session JSON
//	session:<id>:desired     → desired version counter
//	session:<id>:observed    → ReconcileMeta JSON
//	challenge:<id>           → Challenge JSON
//	active_sessions          → set of session IDs
//	user_sessions:<user_id>  → set of session IDs
//	grant:pod:<pod_ip>       → GrantRecord JSON
//	vpn:<user_id>            → VPNConfig JSON (no expiry)
//	vpn_ips                  → set of allocated VPN IPs (10.8.0.x)
package state

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// ContainerSpec describes a single container in a multi-container challenge.
type ContainerSpec struct {
	Name           string            `json:"name"`
	Image          string            `json:"image"`
	Ports          []int             `json:"ports,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	Resources      *Resources        `json:"resources,omitempty"`
	ReadinessProbe *ReadinessProbe   `json:"readiness_probe,omitempty"`
}

type Resources struct {
	CPU    string `json:"cpu,omitempty"`
	Memory string `json:"memory,omitempty"`
}

type ReadinessProbe struct {
	HTTPGet             *HTTPGetAction   `json:"http_get,omitempty"`
	TCPSocket           *TCPSocketAction `json:"tcp_socket,omitempty"`
	Exec                *ExecAction      `json:"exec,omitempty"`
	InitialDelaySeconds int              `json:"initial_delay_seconds,omitempty"`
	PeriodSeconds       int              `json:"period_seconds,omitempty"`
	TimeoutSeconds      int              `json:"timeout_seconds,omitempty"`
	FailureThreshold    int              `json:"failure_threshold,omitempty"`
}

type HTTPGetAction struct {
	Path string `json:"path"`
	Port int    `json:"port"`
}

type TCPSocketAction struct {
	Port int `json:"port"`
}

type ExecAction struct {
	Command []string `json:"command"`
}

// Challenge is registered by CTF devs via POST /api/v1/challenges.
type Challenge struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Single-container fields (mutually exclusive with Containers).
	Image          string          `json:"image,omitempty"`
	DockerfilePath string          `json:"dockerfile_path,omitempty"`
	Tag            string          `json:"tag,omitempty"`
	Resources      *Resources      `json:"resources,omitempty"`
	ReadinessProbe *ReadinessProbe `json:"readiness_probe,omitempty"`
	// Multi-container fields.
	Containers []ContainerSpec `json:"containers,omitempty"`
	// Common fields.
	TTLMinutes      int       `json:"ttl_minutes"`
	Ports           []int     `json:"ports"`
	InternetAllowed bool      `json:"internet_allowed,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// IsMultiContainer returns true when the challenge has multiple containers.
func (c Challenge) IsMultiContainer() bool { return len(c.Containers) > 0 }

// AllPorts returns a deduplicated list of all exposed ports across all containers.
func (c Challenge) AllPorts() []int {
	if !c.IsMultiContainer() {
		return c.Ports
	}
	seen := map[int]bool{}
	var out []int
	for _, ct := range c.Containers {
		for _, p := range ct.Ports {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// Session represents a running challenge instance.
type Session struct {
	ID          string `json:"session_id"`
	UserID      string `json:"user_id"`
	ChallengeID string `json:"challenge_id"`
	PodName     string `json:"pod_name"`
	PodIP       string `json:"pod_ip"`
	// Role is "challenge" or "env"; empty means challenge (legacy records).
	Role      string    `json:"role,omitempty"`
	Status    string    `json:"status"` // creating|running|terminating|terminated|expired|failed
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	VpnIP     string    `json:"vpn_ip,omitempty"`
	// Reconcile bookkeeping.
	ReconcileVersion         int64     `json:"reconcile_version"`
	LastReconciledVersion    int64     `json:"last_reconciled_version"`
	LastReconciledAt         time.Time `json:"last_reconciled_at,omitempty"`
	LastReconciledDurationMs int64     `json:"last_reconciled_duration_ms,omitempty"`
	LastReconcileError       string    `json:"last_reconcile_error,omitempty"`
}

// ReconcileMeta is the observed state stored per-session.
type ReconcileMeta struct {
	DesiredVersion int64     `json:"desired_version"`
	LastReconciled time.Time `json:"last_reconciled"`
	Reason         string    `json:"reason"`
}

// GrantRecord tracks a network access grant for a pod IP.
type GrantRecord struct {
	SessionID string    `json:"session_id"`
	UserID    string    `json:"user_id"`
	PodIP     string    `json:"pod_ip"`
	Status    string    `json:"status"` // applied|pending_revoke|revoked
	GrantedAt time.Time `json:"granted_at"`
}

// Store handles all Redis operations for nexus-engine.
type Store struct {
	client *redis.Client
	ctx    context.Context
}

// New creates a Store from a Redis URL and verifies connectivity.
func New(redisURL string) (*Store, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("invalid redis URL %q: %w", redisURL, err)
	}
	client := redis.NewClient(opts)
	ctx := context.Background()
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping failed: %w", err)
	}
	return &Store{client: client, ctx: ctx}, nil
}

// Close releases the Redis connection.
func (s *Store) Close() error { return s.client.Close() }

// Ping checks Redis connectivity.
func (s *Store) Ping() error { return s.client.Ping(s.ctx).Err() }

// ─── Challenge operations ─────────────────────────────────────────────────────

func (s *Store) SaveChallenge(ch Challenge) error {
	data, err := json.Marshal(ch)
	if err != nil {
		return err
	}
	if err := s.client.Set(s.ctx, fmt.Sprintf("challenge:%s", ch.ID), data, 0).Err(); err != nil {
		return fmt.Errorf("save challenge: %w", err)
	}
	if err := s.client.SAdd(s.ctx, "challenges", ch.ID).Err(); err != nil {
		log.Printf("WARNING: failed to add %s to challenges set: %v", ch.ID, err)
	}
	return nil
}

func (s *Store) GetChallenge(id string) (Challenge, error) {
	data, err := s.client.Get(s.ctx, fmt.Sprintf("challenge:%s", id)).Result()
	if err == redis.Nil {
		return Challenge{}, fmt.Errorf("challenge %q not found", id)
	}
	if err != nil {
		return Challenge{}, err
	}
	var ch Challenge
	return ch, json.Unmarshal([]byte(data), &ch)
}

func (s *Store) ListChallenges() ([]Challenge, error) {
	ids, err := s.client.SMembers(s.ctx, "challenges").Result()
	if err != nil {
		return nil, err
	}
	out := make([]Challenge, 0, len(ids))
	for _, id := range ids {
		ch, err := s.GetChallenge(id)
		if err != nil {
			log.Printf("WARNING: cleaning stale challenge entry %s: %v", id, err)
			s.client.SRem(s.ctx, "challenges", id)
			continue
		}
		out = append(out, ch)
	}
	return out, nil
}

func (s *Store) DeleteChallenge(id string) error {
	if err := s.client.Del(s.ctx, fmt.Sprintf("challenge:%s", id)).Err(); err != nil {
		return fmt.Errorf("delete challenge data: %w", err)
	}
	if err := s.client.SRem(s.ctx, "challenges", id).Err(); err != nil {
		return fmt.Errorf("remove from challenges set: %w", err)
	}
	return nil
}

// ─── Build log operations ─────────────────────────────────────────────────────

// BuildLogEntry represents a single container's build log.
type BuildLogEntry struct {
	ChallengeID string `json:"challenge_id"`
	Container   string `json:"container"`
	Log         string `json:"log"`
}

// SaveBuildLog stores the build log for a specific container.
// Logs expire after 24 hours.
func (s *Store) SaveBuildLog(challengeID, container, logContent string) error {
	key := fmt.Sprintf("build_log:%s:%s", challengeID, container)
	if err := s.client.Set(s.ctx, key, logContent, 24*time.Hour).Err(); err != nil {
		return fmt.Errorf("save build log: %w", err)
	}
	// Track which containers have logs for this challenge.
	if err := s.client.SAdd(s.ctx, fmt.Sprintf("build_log:%s", challengeID), container).Err(); err != nil {
		log.Printf("WARNING: failed to add %s to build_log set for %s: %v", container, challengeID, err)
	}
	return nil
}

// GetBuildLog retrieves the build log for a specific container.
func (s *Store) GetBuildLog(challengeID, container string) (string, error) {
	key := fmt.Sprintf("build_log:%s:%s", challengeID, container)
	log, err := s.client.Get(s.ctx, key).Result()
	if err == redis.Nil {
		return "", fmt.Errorf("build log not found for container %q in challenge %q", container, challengeID)
	}
	if err != nil {
		return "", err
	}
	return log, nil
}

// GetAllBuildLogs retrieves build logs for all containers in a challenge.
func (s *Store) GetAllBuildLogs(challengeID string) (map[string]string, error) {
	containers, err := s.client.SMembers(s.ctx, fmt.Sprintf("build_log:%s", challengeID)).Result()
	if err != nil {
		return nil, err
	}
	logs := make(map[string]string, len(containers))
	for _, container := range containers {
		if log, err := s.GetBuildLog(challengeID, container); err == nil {
			logs[container] = log
		}
	}
	return logs, nil
}

// GetBuildLogLines returns the last N lines of a container's build log.
func (s *Store) GetBuildLogLines(challengeID, container string, lines int) (string, error) {
	log, err := s.GetBuildLog(challengeID, container)
	if err != nil {
		return "", err
	}
	return tailLines(log, lines), nil
}

// tailLines returns the last n lines of a string.
func tailLines(s string, n int) string {
	if n <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}

// ─── Session operations ───────────────────────────────────────────────────────

func (s *Store) SaveSession(sess Session) error {
	ttl := time.Until(sess.ExpiresAt)
	if ttl <= 0 {
		ttl = time.Hour
	}
	data, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("session:%s", sess.ID)
	if err := s.client.Set(s.ctx, key, data, ttl).Err(); err != nil {
		return fmt.Errorf("save session: %w", err)
	}
	if err := s.client.SAdd(s.ctx, "active_sessions", sess.ID).Err(); err != nil {
		log.Printf("WARNING: failed to add %s to active_sessions set: %v", sess.ID, err)
	}
	if err := s.client.SAdd(s.ctx, fmt.Sprintf("user_sessions:%s", sess.UserID), sess.ID).Err(); err != nil {
		log.Printf("WARNING: failed to add %s to user_sessions:%s set: %v", sess.ID, sess.UserID, err)
	}
	return nil
}

func (s *Store) GetSession(id string) (Session, error) {
	data, err := s.client.Get(s.ctx, fmt.Sprintf("session:%s", id)).Result()
	if err == redis.Nil {
		return Session{}, fmt.Errorf("session %q not found", id)
	}
	if err != nil {
		return Session{}, err
	}
	var sess Session
	return sess, json.Unmarshal([]byte(data), &sess)
}

func (s *Store) UpdateSession(sess Session) error {
	key := fmt.Sprintf("session:%s", sess.ID)
	ttl, err := s.client.TTL(s.ctx, key).Result()
	if err != nil || ttl <= 0 {
		ttl = time.Minute
	}
	data, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	return s.client.Set(s.ctx, key, data, ttl).Err()
}

func (s *Store) ExtendSession(id string, extraMinutes int) error {
	key := fmt.Sprintf("session:%s", id)
	currentTTL, err := s.client.TTL(s.ctx, key).Result()
	if err != nil || currentTTL <= 0 {
		return fmt.Errorf("session %q not found or expired", id)
	}
	sess, err := s.GetSession(id)
	if err != nil {
		return err
	}
	extra := time.Duration(extraMinutes) * time.Minute
	sess.ExpiresAt = sess.ExpiresAt.Add(extra)
	data, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	return s.client.Set(s.ctx, key, data, currentTTL+extra).Err()
}

func (s *Store) DeleteSession(id string) error {
	sess, err := s.GetSession(id)
	if err != nil {
		log.Printf("WARNING: DeleteSession GetSession(%s): %v (continuing with cleanup)", id, err)
	}
	if delErr := s.client.Del(s.ctx, fmt.Sprintf("session:%s", id)).Err(); delErr != nil {
		return fmt.Errorf("delete session data: %w", delErr)
	}
	s.client.Del(s.ctx, fmt.Sprintf("session:%s:desired", id))
	s.client.Del(s.ctx, fmt.Sprintf("session:%s:observed", id))
	if remErr := s.client.SRem(s.ctx, "active_sessions", id).Err(); remErr != nil {
		log.Printf("WARNING: failed to remove %s from active_sessions: %v", id, remErr)
	}
	if sess.UserID != "" {
		s.client.SRem(s.ctx, fmt.Sprintf("user_sessions:%s", sess.UserID), id)
	}
	return nil
}

// ListActiveSessions returns sessions with status running or creating.
func (s *Store) ListActiveSessions() ([]Session, error) {
	ids, err := s.client.SMembers(s.ctx, "active_sessions").Result()
	if err != nil {
		return nil, err
	}
	out := make([]Session, 0, len(ids))
	for _, id := range ids {
		sess, err := s.GetSession(id)
		if err != nil {
			s.client.SRem(s.ctx, "active_sessions", id)
			continue
		}
		if sess.Status == "running" || sess.Status == "creating" {
			out = append(out, sess)
		}
	}
	return out, nil
}

// ListAllSessions returns all tracked sessions regardless of status.
func (s *Store) ListAllSessions() ([]Session, error) {
	ids, err := s.client.SMembers(s.ctx, "active_sessions").Result()
	if err != nil {
		return nil, err
	}
	out := make([]Session, 0, len(ids))
	for _, id := range ids {
		sess, err := s.GetSession(id)
		if err != nil {
			s.client.SRem(s.ctx, "active_sessions", id)
			continue
		}
		out = append(out, sess)
	}
	return out, nil
}

// CountUserActiveSessions returns the number of active sessions for a user.
func (s *Store) CountUserActiveSessions(userID string) (int, error) {
	ids, err := s.client.SMembers(s.ctx, fmt.Sprintf("user_sessions:%s", userID)).Result()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, id := range ids {
		sess, err := s.GetSession(id)
		if err != nil {
			s.client.SRem(s.ctx, fmt.Sprintf("user_sessions:%s", userID), id)
			continue
		}
		if sess.Status == "running" || sess.Status == "creating" {
			count++
		}
	}
	return count, nil
}

// ─── Reconcile versioning ─────────────────────────────────────────────────────

// TouchDesiredVersion increments the desired version for a session.
func (s *Store) TouchDesiredVersion(sessionID, reason string) (int64, error) {
	key := fmt.Sprintf("session:%s:desired", sessionID)
	v, err := s.client.Incr(s.ctx, key).Result()
	if err != nil {
		return 0, fmt.Errorf("touch desired version: %w", err)
	}
	if ttl, _ := s.client.TTL(s.ctx, fmt.Sprintf("session:%s", sessionID)).Result(); ttl > 0 {
		s.client.Expire(s.ctx, key, ttl)
	}
	return v, nil
}

// GetDesiredVersion returns the current desired version counter.
func (s *Store) GetDesiredVersion(sessionID string) (int64, error) {
	v, err := s.client.Get(s.ctx, fmt.Sprintf("session:%s:desired", sessionID)).Int64()
	if err == redis.Nil {
		return 0, nil
	}
	return v, err
}

// GetReconcileMeta returns the observed reconcile metadata.
func (s *Store) GetReconcileMeta(sessionID string) (ReconcileMeta, error) {
	data, err := s.client.Get(s.ctx, fmt.Sprintf("session:%s:observed", sessionID)).Result()
	if err == redis.Nil {
		desired, _ := s.GetDesiredVersion(sessionID)
		return ReconcileMeta{DesiredVersion: desired}, nil
	}
	if err != nil {
		return ReconcileMeta{}, err
	}
	var m ReconcileMeta
	return m, json.Unmarshal([]byte(data), &m)
}

// MarkReconcileSuccess records a successful reconcile.
func (s *Store) MarkReconcileSuccess(sessionID string, version int64, duration time.Duration, reason string) error {
	meta := ReconcileMeta{DesiredVersion: version, LastReconciled: time.Now().UTC(), Reason: reason}
	data, _ := json.Marshal(meta)
	key := fmt.Sprintf("session:%s:observed", sessionID)
	ttl, _ := s.client.TTL(s.ctx, fmt.Sprintf("session:%s", sessionID)).Result()
	if ttl <= 0 {
		ttl = time.Hour
	}
	s.client.Set(s.ctx, key, data, ttl)

	sess, err := s.GetSession(sessionID)
	if err != nil {
		return fmt.Errorf("MarkReconcileSuccess GetSession(%s): %w", sessionID, err)
	}
	sess.LastReconciledVersion = version
	sess.LastReconciledAt = meta.LastReconciled
	sess.LastReconciledDurationMs = duration.Milliseconds()
	sess.LastReconcileError = ""
	return s.UpdateSession(sess)
}

// MarkReconcileFailure records a failed reconcile.
func (s *Store) MarkReconcileFailure(sessionID, errMsg string) error {
	sess, err := s.GetSession(sessionID)
	if err != nil {
		return nil
	}
	sess.LastReconcileError = errMsg
	sess.LastReconciledAt = time.Now().UTC()
	return s.UpdateSession(sess)
}

// ─── Grant operations ─────────────────────────────────────────────────────────

func (s *Store) SaveGrant(g GrantRecord) error {
	data, err := json.Marshal(g)
	if err != nil {
		return err
	}
	return s.client.Set(s.ctx, fmt.Sprintf("grant:pod:%s", g.PodIP), data, 0).Err()
}

func (s *Store) GetGrant(podIP string) (GrantRecord, error) {
	data, err := s.client.Get(s.ctx, fmt.Sprintf("grant:pod:%s", podIP)).Result()
	if err == redis.Nil {
		return GrantRecord{}, fmt.Errorf("grant for pod %q not found", podIP)
	}
	if err != nil {
		return GrantRecord{}, err
	}
	var g GrantRecord
	return g, json.Unmarshal([]byte(data), &g)
}

func (s *Store) DeleteGrant(podIP string) error {
	return s.client.Del(s.ctx, fmt.Sprintf("grant:pod:%s", podIP)).Err()
}

// ListGrants returns every stored network grant. The reconciler uses it to
// retry revokes for pods that no longer exist.
func (s *Store) ListGrants() ([]GrantRecord, error) {
	var out []GrantRecord
	iter := s.client.Scan(s.ctx, 0, "grant:pod:*", 100).Iterator()
	for iter.Next(s.ctx) {
		data, err := s.client.Get(s.ctx, iter.Val()).Result()
		if err != nil {
			continue
		}
		var g GrantRecord
		if json.Unmarshal([]byte(data), &g) == nil {
			out = append(out, g)
		}
	}
	return out, iter.Err()
}

// ─── VPN operations ───────────────────────────────────────────────────────────

// VPNConfig holds the per-user WireGuard configuration stored in Redis.
type VPNConfig struct {
	UserID     string `json:"user_id"`
	PublicKey  string `json:"public_key"`
	PrivateKey string `json:"private_key"`
	VPNip      string `json:"vpn_ip"`
}

// GetVPNConfig retrieves the VPN config for a user. Returns nil, nil when not found.
func (s *Store) GetVPNConfig(userID string) (*VPNConfig, error) {
	data, err := s.client.Get(s.ctx, fmt.Sprintf("vpn:%s", userID)).Result()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg VPNConfig
	if err := json.Unmarshal([]byte(data), &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// SetVPNConfig persists a VPN config and records the allocated IP.
func (s *Store) SetVPNConfig(cfg *VPNConfig) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := s.client.Set(s.ctx, fmt.Sprintf("vpn:%s", cfg.UserID), data, 0).Err(); err != nil {
		return fmt.Errorf("set vpn config: %w", err)
	}
	// Track allocated IPs so GetNextAvailableVPNIP can skip them.
	if err := s.client.SAdd(s.ctx, "vpn_ips", cfg.VPNip).Err(); err != nil {
		log.Printf("WARNING: failed to add %s to vpn_ips set: %v", cfg.VPNip, err)
	}
	return nil
}

// ReleaseVPNIP removes an allocated IP from the vpn_ips pool.
// Safe to call when a provisioning step fails after ClaimNextAvailableVPNIP.
func (s *Store) ReleaseVPNIP(ip string) error {
	if ip == "" {
		return nil
	}
	return s.client.SRem(s.ctx, "vpn_ips", ip).Err()
}

// DeleteVPNConfig removes a user's VPN config and frees their IP.
func (s *Store) DeleteVPNConfig(userID string) error {
	cfg, err := s.GetVPNConfig(userID)
	if err == nil && cfg != nil {
		s.client.SRem(s.ctx, "vpn_ips", cfg.VPNip)
	}
	return s.client.Del(s.ctx, fmt.Sprintf("vpn:%s", userID)).Err()
}

// ListVPNConfigs scans and returns all persisted per-user VPN configs.
func (s *Store) ListVPNConfigs() ([]*VPNConfig, error) {
	var configs []*VPNConfig
	iter := s.client.Scan(s.ctx, 0, "vpn:*", 100).Iterator()
	for iter.Next(s.ctx) {
		data, err := s.client.Get(s.ctx, iter.Val()).Result()
		if err == redis.Nil {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("get %s: %w", iter.Val(), err)
		}
		var cfg VPNConfig
		if err := json.Unmarshal([]byte(data), &cfg); err != nil {
			log.Printf("WARNING: invalid VPN config at %s: %v", iter.Val(), err)
			continue
		}
		if cfg.UserID != "" && cfg.PublicKey != "" && cfg.VPNip != "" {
			configs = append(configs, &cfg)
		}
	}
	if err := iter.Err(); err != nil {
		return nil, fmt.Errorf("scan vpn configs: %w", err)
	}
	return configs, nil
}

// GetNextAvailableVPNIP returns the next free IP in 10.8.0.0/22 (10.8.0.2-10.8.3.254).
// Returns an error if the pool is exhausted (~1015 concurrent users).
// Deprecated: Use ClaimNextAvailableVPNIP for atomic allocation.
func (s *Store) GetNextAvailableVPNIP() (string, error) {
	return s.ClaimNextAvailableVPNIP()
}

// claimVPNIPScript atomically finds and claims a free VPN IP in 10.8.0.0/22.
var claimVPNIPScript = redis.NewScript(`
local allocated = redis.call('SMEMBERS', KEYS[1])
local taken = {}
for _, ip in ipairs(allocated) do taken[ip] = true end
for o = 0, 3 do
  for i = 1, 254 do
    if not (o == 0 and i == 1) then
      local ip = '10.8.' .. o .. '.' .. i
      if not taken[ip] then
        redis.call('SADD', KEYS[1], ip)
        return ip
      end
    end
  end
end
return nil
`)

// ClaimNextAvailableVPNIP atomically finds and claims the next free IP
// in 10.8.0.0/22 using a Lua script. Returns an error if the
// pool is exhausted (~1015 concurrent users).
func (s *Store) ClaimNextAvailableVPNIP() (string, error) {
	result, err := claimVPNIPScript.Run(s.ctx, s.client, []string{"vpn_ips"}).Result()
	if err != nil {
		return "", fmt.Errorf("no available VPN IPs: %w", err)
	}
	ip, ok := result.(string)
	if !ok {
		return "", fmt.Errorf("unexpected Lua script return type: %T", result)
	}
	return ip, nil
}
