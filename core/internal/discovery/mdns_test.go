package discovery

import (
	"testing"

	"github.com/bridge-connect/bridge/core/internal/crypto"
)

func TestSelfFilteringAndStaleDeduplication(t *testing.T) {
	id, err := crypto.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(id, "MacBook", "darwin", 53317, nil)
	if !svc.isLocalEndpoint("127.0.0.1", 53317) {
		t.Fatalf("expected 127.0.0.1:53317 to be treated as local")
	}
	if svc.isLocalEndpoint("127.0.0.1", 53318) {
		t.Fatalf("different port must not be treated as local")
	}

	svc.upsertPeer(DiscoveredPeer{
		DeviceID:  "old-ghost-id",
		Name:      "Phone",
		Addresses: []string{"192.168.1.25"},
		Port:      53317,
		Online:    true,
	})
	svc.upsertPeer(DiscoveredPeer{
		DeviceID:  "live-id",
		Name:      "Phone",
		Addresses: []string{"192.168.1.25"},
		Port:      53317,
		Online:    true,
	})
	svc.removeStalePeersByAddr("192.168.1.25", 53317, "live-id")
	peers := svc.ListPeers()
	if len(peers) != 1 || peers[0].DeviceID != "live-id" {
		t.Fatalf("expected only live-id after dedup, got %+v", peers)
	}
}
