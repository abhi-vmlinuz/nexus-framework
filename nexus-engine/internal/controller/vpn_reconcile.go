package controller

import (
	"context"
	"log"
	"time"

	pb "github.com/abhi-vmlinuz/nexus-framework/nexus-engine/gen/contracts/nexus/nodeagent/v1"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/nodeagent"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/state"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/telemetry"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var metricVPNActiveHandshakes = promauto.NewGauge(prometheus.GaugeOpts{
	Name: "nexus_vpn_active_handshakes",
	Help: "Current WireGuard peers with handshake within 180s.",
})

// VPNStore is the subset of state.Store needed for WireGuard reconciliation.
type VPNStore interface {
	ListVPNConfigs() ([]*state.VPNConfig, error)
}

// VPNAgent is the subset of nodeagent.Client needed for WireGuard reconciliation.
type VPNAgent interface {
	GetWireGuardStatus(ctx context.Context) (*pb.GetWireGuardStatusResponse, error)
	EnsureWireGuardPeer(ctx context.Context, userID, publicKey, vpnIP string) error
	RevokeWireGuardPeer(ctx context.Context, userID, publicKey string) error
}

// ReconcileVPNPeers converges live wg0 + wg0.conf to match Redis vpn:* state.
// Missing or IP-mismatched peers are re-ensured; orphaned/zombie keys not in
// Redis are revoked. No-ops cleanly when wg0 is down (e.g. dev mode).
func ReconcileVPNPeers(ctx context.Context, store VPNStore, agent VPNAgent) {
	reconcileVPNPeers(ctx, store, agent, nil, nil)
}

func reconcileVPNPeers(
	ctx context.Context,
	store VPNStore,
	agent VPNAgent,
	tel *telemetry.Logger,
	seenHandshakes map[string]bool,
) {
	if store == nil || agent == nil {
		return
	}

	status, err := agent.GetWireGuardStatus(ctx)
	if err != nil {
		log.Printf("[VPN-RECONCILE] GetWireGuardStatus failed: %v", err)
		return
	}
	if !status.GetInterfaceUp() {
		metricVPNActiveHandshakes.Set(0)
		return
	}

	desired, err := store.ListVPNConfigs()
	if err != nil {
		log.Printf("[VPN-RECONCILE] ListVPNConfigs failed: %v", err)
		return
	}

	desiredByPubKey := make(map[string]*state.VPNConfig, len(desired))
	for _, cfg := range desired {
		desiredByPubKey[cfg.PublicKey] = cfg
	}

	liveByPubKey := make(map[string]*pb.WireGuardPeer, len(status.GetPeers()))
	activeHandshakes := 0
	for _, peer := range status.GetPeers() {
		liveByPubKey[peer.GetPublicKey()] = peer
		if peer.GetConnected() {
			activeHandshakes++
			if cfg, ok := desiredByPubKey[peer.GetPublicKey()]; ok && tel != nil && seenHandshakes != nil && !seenHandshakes[cfg.UserID] {
				seenHandshakes[cfg.UserID] = true
				tel.Append(telemetry.Event{
					Type:   string(telemetry.VPNHandshakeSeen),
					UserID: cfg.UserID,
					Status: "connected",
					Detail: cfg.VPNip,
				})
			}
		}
	}
	metricVPNActiveHandshakes.Set(float64(activeHandshakes))

	// 1. Prune orphaned/zombie peers before ensuring desired peers so stale keys
	// holding an IP are cleared first.
	for _, peer := range status.GetPeers() {
		if _, ok := desiredByPubKey[peer.GetPublicKey()]; !ok {
			if err := agent.RevokeWireGuardPeer(ctx, "orphan", peer.GetPublicKey()); err != nil {
				log.Printf("[VPN-RECONCILE] prune orphan peer %s failed: %v", peer.GetPublicKey(), err)
			} else {
				log.Printf("[VPN-RECONCILE] pruned orphan peer %s (ip=%s)", peer.GetPublicKey(), peer.GetVpnIp())
			}
		}
	}

	// 2. Restore missing peers or fix IP drift.
	for _, cfg := range desired {
		live, ok := liveByPubKey[cfg.PublicKey]
		if !ok || live.GetVpnIp() != cfg.VPNip {
			if err := agent.EnsureWireGuardPeer(ctx, cfg.UserID, cfg.PublicKey, cfg.VPNip); err != nil {
				log.Printf("[VPN-RECONCILE] ensure peer user=%s ip=%s failed: %v", cfg.UserID, cfg.VPNip, err)
			} else {
				log.Printf("[VPN-RECONCILE] synced peer user=%s ip=%s", cfg.UserID, cfg.VPNip)
			}
		}
	}
}

// StartVPNReconciler runs an immediate WireGuard reconcile pass and repeats on
// interval until ctx is cancelled.
func StartVPNReconciler(ctx context.Context, store *state.Store, agent *nodeagent.Client, tel *telemetry.Logger, interval time.Duration) {
	if store == nil || agent == nil {
		return
	}
	if interval <= 0 {
		interval = 60 * time.Second
	}
	seenHandshakes := make(map[string]bool)
	go func() {
		reconcileVPNPeers(ctx, store, agent, tel, seenHandshakes)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				reconcileVPNPeers(ctx, store, agent, tel, seenHandshakes)
			}
		}
	}()
}
