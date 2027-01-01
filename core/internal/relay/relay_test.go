package relay

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bridge-connect/bridge/core/internal/crypto"
)

func TestZeroKnowledgeRelayEndToEndMutualTLS13(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	idA, err := crypto.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idB, err := crypto.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	relaySrv := NewServer()
	ts := httptest.NewServer(relaySrv.Handler())
	defer ts.Close()

	// Device B accepts relayed streams ONLY from trusted Device A and wraps them in end-to-end TLS 1.3 mTLS!
	acceptedDone := make(chan []byte, 1)
	clientB := NewClient(idB, func(peerID string) bool {
		return peerID == idA.DeviceID
	}, func(rawConn net.Conn) {
		defer rawConn.Close()
		tlsConn := tls.Server(rawConn, idB.ServerTLSConfig())
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			t.Errorf("server TLS 1.3 handshake over relay failed: %v", err)
			return
		}
		state := tlsConn.ConnectionState()
		if len(state.PeerCertificates) == 0 {
			t.Errorf("missing mTLS client certificate")
			return
		}
		gotPeerID, _, _, err := crypto.ExtractDeviceIDFromCert(state.PeerCertificates[0])
		if err != nil || gotPeerID != idA.DeviceID {
			t.Errorf("unexpected peer cert ID: %s err=%v", gotPeerID, err)
			return
		}
		data, _ := io.ReadAll(tlsConn)
		acceptedDone <- data
	})
	defer clientB.Stop()
	clientB.Configure(ctx, true, ts.URL)

	// Wait until Device B is registered on the relay.
	clientA := NewClient(idA, func(string) bool { return false }, nil)
	defer clientA.Stop()
	clientA.Configure(ctx, true, ts.URL)

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		pres, err := clientA.CheckPresence(ctx, []string{idB.DeviceID})
		if err == nil && pres[idB.DeviceID] {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Device A dials Device B through the relay and runs pinned TLS 1.3 client handshake end-to-end.
	rawStream, err := clientA.DialPeer(ctx, idB.DeviceID)
	if err != nil {
		t.Fatalf("DialPeer over relay failed: %v", err)
	}
	tlsClient := tls.Client(rawStream, idA.ClientTLSConfig(idB.DeviceID, idB.CertSHA256))
	if err := tlsClient.HandshakeContext(ctx); err != nil {
		_ = rawStream.Close()
		t.Fatalf("client TLS 1.3 handshake over relay failed: %v", err)
	}
	secretPayload := []byte("zero-knowledge-e2ee-over-tls13-relay-payload")
	if _, err := tlsClient.Write(secretPayload); err != nil {
		t.Fatal(err)
	}
	_ = tlsClient.Close()

	select {
	case got := <-acceptedDone:
		if !bytes.Equal(got, secretPayload) {
			t.Fatalf("payload mismatch: got %q want %q", string(got), string(secretPayload))
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for relayed TLS 1.3 payload")
	}

	// Untrusted Device C trying to connect to Device B must time out / fail cleanly because B ignores untrusted peers.
	idC, _ := crypto.LoadOrCreateIdentity(t.TempDir())
	clientC := NewClient(idC, nil, nil)
	clientC.Configure(ctx, true, ts.URL)
	defer clientC.Stop()

	shortCtx, shortCancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer shortCancel()
	if _, err := clientC.DialPeer(shortCtx, idB.DeviceID); err == nil {
		t.Fatalf("expected untrusted peer tunnel dial to be ignored by Device B")
	}
}

func TestRelayRateLimitAndNoncePruning(t *testing.T) {
	srv := NewServer()
	now := time.Now().UnixMilli()
	// Pre-fill expired nonces beyond pruning threshold and verify they get evicted.
	for i := 0; i < maxNonces/4+5; i++ {
		srv.nonces["old:"+string(rune(i))] = now - maxClockSkew.Milliseconds() - 10_000
	}
	id, err := crypto.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, "http://relay.local/v1/relay/presence", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.RemoteAddr = "198.51.100.10:12345"
	if err := signRequest(req, id, "presence", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.authenticateRequest(req, "presence", ""); err != nil {
		t.Fatalf("expected auth after nonce pruning to succeed: %v", err)
	}
	if len(srv.nonces) != 1 {
		t.Fatalf("expected expired nonces to be pruned, got %d remaining", len(srv.nonces))
	}

	// Verify per-IP auth rate limiting.
	for i := 0; i < maxRelayAuthPerMin-1; i++ {
		if !srv.allowAuthAttempt("198.51.100.10:12345") {
			t.Fatalf("rate limiter tripped early at %d", i)
		}
	}
	if srv.allowAuthAttempt("198.51.100.10:12345") {
		t.Fatalf("expected rate limit after %d attempts", maxRelayAuthPerMin)
	}
}

func TestProbeRelay(t *testing.T) {
	ts := httptest.NewServer(NewServer().Handler())
	defer ts.Close()

	res := ProbeRelay(context.Background(), ts.URL)
	if !res.Reachable {
		t.Fatalf("expected relay reachable, got %+v", res)
	}
	if res.Mode != "zero-knowledge-tls13-passthrough" {
		t.Fatalf("unexpected mode: %q", res.Mode)
	}

	bad := ProbeRelay(context.Background(), "not-a-url")
	if bad.Reachable || bad.Error == "" {
		t.Fatalf("expected invalid URL failure, got %+v", bad)
	}

	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()
	down := ProbeRelay(context.Background(), closedURL)
	if down.Reachable || down.Error == "" {
		t.Fatalf("expected unreachable relay failure, got %+v", down)
	}
}
