package controller

import (
	"context"
	"testing"

	pb "github.com/abhi-vmlinuz/nexus-framework/nexus-engine/gen/contracts/nexus/nodeagent/v1"
	"github.com/abhi-vmlinuz/nexus-framework/nexus-engine/internal/state"
)

type fakeVPNStore struct {
	configs []*state.VPNConfig
}

func (f *fakeVPNStore) ListVPNConfigs() ([]*state.VPNConfig, error) {
	return f.configs, nil
}

type fakeVPNAgent struct {
	status  *pb.GetWireGuardStatusResponse
	ensured []string
	revoked []string
}

func (f *fakeVPNAgent) GetWireGuardStatus(context.Context) (*pb.GetWireGuardStatusResponse, error) {
	return f.status, nil
}

func (f *fakeVPNAgent) EnsureWireGuardPeer(_ context.Context, userID, publicKey, vpnIP string) error {
	f.ensured = append(f.ensured, userID+":"+publicKey+":"+vpnIP)
	return nil
}

func (f *fakeVPNAgent) RevokeWireGuardPeer(_ context.Context, userID, publicKey string) error {
	f.revoked = append(f.revoked, userID+":"+publicKey)
	return nil
}

func TestReconcileVPNPeers_RestoresMissingFixesDriftAndPrunesOrphans(t *testing.T) {
	store := &fakeVPNStore{
		configs: []*state.VPNConfig{
			{UserID: "alice", PublicKey: "aliceKey", VPNip: "10.8.0.2"},
			{UserID: "bob", PublicKey: "bobKey", VPNip: "10.8.0.3"},
			{UserID: "carol", PublicKey: "carolKey", VPNip: "10.8.0.4"},
		},
	}
	agent := &fakeVPNAgent{
		status: &pb.GetWireGuardStatusResponse{
			InterfaceUp: true,
			Peers: []*pb.WireGuardPeer{
				{PublicKey: "aliceKey", VpnIp: "10.8.0.2"},  // in sync
				{PublicKey: "bobKey", VpnIp: "10.8.0.99"},   // IP drift
				{PublicKey: "zombieKey", VpnIp: "10.8.0.4"}, // orphan
				// carolKey missing
			},
		},
	}

	ReconcileVPNPeers(context.Background(), store, agent)

	if len(agent.revoked) != 1 || agent.revoked[0] != "orphan:zombieKey" {
		t.Fatalf("unexpected revoked: %v", agent.revoked)
	}
	if len(agent.ensured) != 2 ||
		agent.ensured[0] != "bob:bobKey:10.8.0.3" ||
		agent.ensured[1] != "carol:carolKey:10.8.0.4" {
		t.Fatalf("unexpected ensured: %v", agent.ensured)
	}
}

func TestReconcileVPNPeers_NoopsWhenInterfaceDown(t *testing.T) {
	store := &fakeVPNStore{
		configs: []*state.VPNConfig{
			{UserID: "alice", PublicKey: "aliceKey", VPNip: "10.8.0.2"},
		},
	}
	agent := &fakeVPNAgent{
		status: &pb.GetWireGuardStatusResponse{InterfaceUp: false},
	}

	ReconcileVPNPeers(context.Background(), store, agent)

	if len(agent.ensured) != 0 || len(agent.revoked) != 0 {
		t.Fatalf("expected no-op when wg0 down, got ensured=%v revoked=%v", agent.ensured, agent.revoked)
	}
}
