package controller

import (
	"context"
	"log"
	"time"

	pb "github.com/abhi-vmlinuz/nexus-framework/nexus-engine/gen/contracts/nexus/nodeagent/v1"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/nodeagent"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/state"
)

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
	if store == nil || agent == nil {
		return
	}

	status, err := agent.GetWireGuardStatus(ctx)
	if err != nil {
		log.Printf("[VPN-RECONCILE] GetWireGuardStatus failed: %v", err)
		return
	}
	if !status.GetInterfaceUp() {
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
	for _, peer := range status.GetPeers() {
		liveByPubKey[peer.GetPublicKey()] = peer
	}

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
func StartVPNReconciler(ctx context.Context, store *state.Store, agent *nodeagent.Client, interval time.Duration) {
	if store == nil || agent == nil {
		return
	}
	if interval <= 0 {
		interval = 60 * time.Second
	}
	go func() {
		ReconcileVPNPeers(ctx, store, agent)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				ReconcileVPNPeers(ctx, store, agent)
			}
		}
	}()
}
