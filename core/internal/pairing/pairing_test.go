package pairing

import (
	"testing"

	"github.com/bridge-connect/bridge/core/internal/crypto"
	"github.com/bridge-connect/bridge/core/internal/storage"
)

func TestPairingQRSASAndRateLimit(t *testing.T) {
	id, err := crypto.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	peerID, err := crypto.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	mgr := NewManager(id, store)

	// QR round-trip + single-use enforcement
	p, uri, err := mgr.GenerateQR("MacBook", "darwin", []string{"127.0.0.1:53317"})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseQR(uri)
	if err != nil || parsed.DeviceID != p.DeviceID {
		t.Fatalf("ParseQR failed: %+v err=%v", parsed, err)
	}

	req := PairRequest{
		DeviceID:     peerID.DeviceID,
		Name:         "Pixel",
		OS:           "android",
		PublicKeyB64: peerID.PublicKeyBase64(),
		CertSHA256:   peerID.CertSHA256,
		Nonce:        "abc123",
		QRToken:      parsed.PairingNonce,
		Port:         53317,
	}
	resp, _, err := mgr.HandleIncomingRequest(req, "192.168.1.50", "MacBook", "darwin")
	if err != nil || !resp.AutoApproved {
		t.Fatalf("expected QR auto-approved pairing, got %+v err=%v", resp, err)
	}
	// Replay must fail
	if _, _, err := mgr.HandleIncomingRequest(req, "192.168.1.50", "MacBook", "darwin"); err == nil {
		t.Fatalf("expected single-use QR replay rejection")
	}

	// Manual SAS confirmation flow
	manualReq := req
	manualReq.QRToken = ""
	resp2, sess, err := mgr.HandleIncomingRequest(manualReq, "192.168.1.51", "MacBook", "darwin")
	if err != nil || resp2.AutoApproved || sess == nil {
		t.Fatalf("expected pending SAS session, got resp=%+v err=%v", resp2, err)
	}
	if _, err := mgr.ConfirmSession(sess.SessionID); err != nil {
		t.Fatalf("ConfirmSession failed: %v", err)
	}

	// Spoofed DeviceID / PublicKeyB64 mismatch must be rejected
	spoofReq := req
	spoofReq.DeviceID = "0000000000000000000000000000000000000000000000000000000000000000"
	if _, _, err := mgr.HandleIncomingRequest(spoofReq, "192.168.1.52", "MacBook", "darwin"); err == nil {
		t.Fatalf("expected mismatched DeviceID/PublicKeyB64 to be rejected")
	}

	// Rate limiter
	for i := 0; i < maxPairingAttempts; i++ {
		if !mgr.AllowAttempt("10.0.0.9") {
			t.Fatalf("rate limit tripped early at %d", i)
		}
	}
	if mgr.AllowAttempt("10.0.0.9") {
		t.Fatalf("expected rate limit after %d attempts", maxPairingAttempts)
	}
}
