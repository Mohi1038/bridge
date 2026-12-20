package crypto

import (
	"bytes"
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestIdentityPersistenceAndSignature(t *testing.T) {
	dir := t.TempDir()
	id1, err := LoadOrCreateIdentity(dir)
	if err != nil {
		t.Fatalf("LoadOrCreateIdentity failed: %v", err)
	}
	id2, err := LoadOrCreateIdentity(dir)
	if err != nil {
		t.Fatalf("reload identity failed: %v", err)
	}
	if id1.DeviceID != id2.DeviceID {
		t.Fatalf("device ID mismatch across reload: %s != %s", id1.DeviceID, id2.DeviceID)
	}
	if id1.CertSHA256 != id2.CertSHA256 {
		t.Fatalf("cert sha256 mismatch across reload")
	}

	msg := []byte("bridge-v1-auth-challenge")
	sig := id1.Sign(msg)
	if err := VerifySignature(id2.PublicKeyBase64(), msg, sig); err != nil {
		t.Fatalf("VerifySignature failed: %v", err)
	}
	if err := VerifySignature(id2.PublicKeyBase64(), []byte("tampered"), sig); err == nil {
		t.Fatalf("expected signature verification to fail on tampered payload")
	}
}

func TestDeriveSASSymmetry(t *testing.T) {
	sas1, err := DeriveSAS("fpA", "fpB", "nonceA", "nonceB")
	if err != nil {
		t.Fatalf("DeriveSAS failed: %v", err)
	}
	sas2, err := DeriveSAS("fpB", "fpA", "nonceB", "nonceA")
	if err != nil {
		t.Fatalf("DeriveSAS reverse failed: %v", err)
	}
	if sas1 != sas2 || len(sas1) != 6 {
		t.Fatalf("expected identical 6-digit SAS, got %q and %q", sas1, sas2)
	}
	vec, err := DeriveSAS("aaaa", "bbbb", "nonce1", "nonce2")
	if err != nil {
		t.Fatalf("DeriveSAS golden vector failed: %v", err)
	}
	if vec != "775238" {
		t.Fatalf("golden SAS vector mismatch: got %q want %q", vec, "775238")
	}
}

func TestMutualTLS13Pinning(t *testing.T) {
	alice, err := LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatalf("alice identity: %v", err)
	}
	bob, err := LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatalf("bob identity: %v", err)
	}
	eve, err := LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatalf("eve identity: %v", err)
	}

	ln, err := tls.Listen("tcp", "127.0.0.1:0", bob.ServerTLSConfig())
	if err != nil {
		t.Fatalf("tls listen: %v", err)
	}
	defer ln.Close()

	errCh := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			errCh <- err
			return
		}
		defer conn.Close()
		tlsConn := conn.(*tls.Conn)
		if err := tlsConn.Handshake(); err != nil {
			errCh <- err
			return
		}
		buf := make([]byte, 4)
		_, _ = tlsConn.Read(buf)
		_, _ = tlsConn.Write([]byte("pong"))
		errCh <- nil
	}()

	// Valid pinned connection from Alice -> Bob
	conn, err := tls.Dial("tcp", ln.Addr().String(), alice.ClientTLSConfig(bob.DeviceID, bob.CertSHA256))
	if err != nil {
		t.Fatalf("expected pinned TLS 1.3 dial to succeed: %v", err)
	}
	if conn.ConnectionState().Version != tls.VersionTLS13 {
		t.Fatalf("expected TLS 1.3, got 0x%x", conn.ConnectionState().Version)
	}
	_, _ = conn.Write([]byte("ping"))
	resp := make([]byte, 4)
	_, _ = conn.Read(resp)
	conn.Close()
	if !bytes.Equal(resp, []byte("pong")) {
		t.Fatalf("unexpected response %q", resp)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("server handshake error: %v", err)
	}

	// Wrong pin must be rejected (MITM defense)
	ln2, err := tls.Listen("tcp", "127.0.0.1:0", eve.ServerTLSConfig())
	if err != nil {
		t.Fatalf("eve tls listen: %v", err)
	}
	defer ln2.Close()
	go func() {
		c, err := ln2.Accept()
		if err == nil {
			_ = c.(*tls.Conn).Handshake()
			c.Close()
		}
	}()

	badConn, err := net.Dial("tcp", ln2.Addr().String())
	if err != nil {
		t.Fatalf("raw dial: %v", err)
	}
	tConn := tls.Client(badConn, alice.ClientTLSConfig(bob.DeviceID, bob.CertSHA256))
	if err := tConn.Handshake(); err == nil {
		tConn.Close()
		t.Fatalf("expected handshake to fail when peer identity/pin does not match")
	}
	tConn.Close()
}

func TestSPKIPinningAllowsLeafCertRotationForSameDeviceKey(t *testing.T) {
	alice, err := LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bobDir := t.TempDir()
	bob1, err := LoadOrCreateIdentity(bobDir)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate leaf X.509 certificate renewal while keeping the exact same ECDSA P-256 keypair.
	if err := os.Remove(filepath.Join(bobDir, identityCertFile)); err != nil {
		t.Fatal(err)
	}
	bob2, err := LoadOrCreateIdentity(bobDir)
	if err != nil {
		t.Fatal(err)
	}
	if bob1.DeviceID != bob2.DeviceID {
		t.Fatalf("expected identical DeviceID across cert renewal, got %s vs %s", bob1.DeviceID, bob2.DeviceID)
	}
	if bob1.CertSHA256 == bob2.CertSHA256 {
		t.Fatal("expected rotated X.509 certificate to have a new CertSHA256")
	}

	ln, err := tls.Listen("tcp", "127.0.0.1:0", bob2.ServerTLSConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil {
			_ = c.(*tls.Conn).Handshake()
			c.Close()
		}
	}()

	// SPKI DeviceID pinning succeeds seamlessly after Bob rotates his leaf cert.
	conn, err := tls.Dial("tcp", ln.Addr().String(), alice.ClientTLSConfig(bob1.DeviceID, ""))
	if err != nil {
		t.Fatalf("expected SPKI-pinned TLS 1.3 handshake to succeed after leaf cert rotation: %v", err)
	}
	conn.Close()
}
