package relay

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bridge-connect/bridge/core/internal/crypto"
	"github.com/google/uuid"
)

const (
	maxClockSkew       = 5 * time.Minute
	maxRelayAuthPerMin = 60
	maxListeners       = 4096
	maxPendingTunnels  = 1024
	maxNonces          = 16384
)

var (
	errRateLimited     = errors.New("too many relay authentication attempts")
	errNonceLimit      = errors.New("relay nonce table at capacity")
)

type controlFrame struct {
	Type         string `json:"type"` // "registered" | "ping" | "incoming"
	SessionID    string `json:"sessionId,omitempty"`
	FromDeviceID string `json:"fromDeviceId,omitempty"`
}

type controlSession struct {
	deviceID string
	conn     net.Conn
	mu       sync.Mutex
}

func (cs *controlSession) send(frame controlFrame) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	raw, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	_ = cs.conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
	_, err = cs.conn.Write(append(raw, '\n'))
	_ = cs.conn.SetWriteDeadline(time.Time{})
	return err
}

type pendingTunnel struct {
	sessionID string
	callerID  string
	targetID  string
	acceptCh  chan net.Conn
}

// Server is a lightweight, self-hostable, zero-knowledge Bridge rendezvous & encrypted-stream relay.
// It authenticates device public keys via ECDSA P-256 signatures and splices opaque end-to-end
// TLS 1.3 mTLS byte streams between peers without terminating inner TLS or storing files.
type Server struct {
	mu          sync.RWMutex
	listeners   map[string]*controlSession
	pending     map[string]*pendingTunnel
	nonces      map[string]int64
	rateBuckets map[string][]int64
}

// NewServer creates a new zero-knowledge Relay Server handler.
func NewServer() *Server {
	return &Server{
		listeners:   make(map[string]*controlSession),
		pending:     make(map[string]*pendingTunnel),
		nonces:      make(map[string]int64),
		rateBuckets: make(map[string][]int64),
	}
}

// Handler returns the HTTP mux for mounting or running standalone.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/relay/health", s.handleHealth)
	mux.HandleFunc("GET /v1/relay/presence", s.handlePresence)
	mux.HandleFunc("GET /v1/relay/listen", s.handleListen)
	mux.HandleFunc("GET /v1/relay/connect", s.handleConnect)
	mux.HandleFunc("GET /v1/relay/accept", s.handleAccept)
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	count := len(s.listeners)
	s.mu.RUnlock()
	writeRelayJSON(w, http.StatusOK, map[string]any{
		"status":        "ok",
		"onlineDevices": count,
		"mode":          "zero-knowledge-tls13-passthrough",
	})
}

func (s *Server) handlePresence(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticateRequest(r, "presence", ""); err != nil {
		writeAuthError(w, err)
		return
	}
	ids := strings.Split(r.URL.Query().Get("ids"), ",")
	online := make(map[string]bool, len(ids))
	s.mu.RLock()
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		_, ok := s.listeners[id]
		online[id] = ok
	}
	s.mu.RUnlock()
	writeRelayJSON(w, http.StatusOK, map[string]any{"online": online})
}

func (s *Server) handleListen(w http.ResponseWriter, r *http.Request) {
	deviceID, err := s.authenticateRequest(r, "listen", "")
	if err != nil {
		writeAuthError(w, err)
		return
	}
	s.mu.RLock()
	_, alreadyListening := s.listeners[deviceID]
	listenerCount := len(s.listeners)
	s.mu.RUnlock()
	if !alreadyListening && listenerCount >= maxListeners {
		writeRelayError(w, http.StatusServiceUnavailable, "relay listener capacity reached")
		return
	}
	conn, err := hijackUpgrade(w, "bridge-relay-control/1")
	if err != nil {
		return
	}

	sess := &controlSession{deviceID: deviceID, conn: conn}
	s.mu.Lock()
	if old, ok := s.listeners[deviceID]; ok {
		_ = old.conn.Close()
	}
	s.listeners[deviceID] = sess
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		if cur, ok := s.listeners[deviceID]; ok && cur == sess {
			delete(s.listeners, deviceID)
		}
		s.mu.Unlock()
		_ = conn.Close()
	}()

	if err := sess.send(controlFrame{Type: "registered"}); err != nil {
		return
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 512)
		for {
			if _, err := conn.Read(buf); err != nil {
				return
			}
		}
	}()

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			if err := sess.send(controlFrame{Type: "ping"}); err != nil {
				return
			}
		}
	}
}

func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	targetID := strings.TrimSpace(r.URL.Query().Get("target"))
	if targetID == "" {
		writeRelayError(w, http.StatusBadRequest, "missing target parameter")
		return
	}
	callerID, err := s.authenticateRequest(r, "connect", targetID)
	if err != nil {
		writeAuthError(w, err)
		return
	}

	s.mu.RLock()
	targetSess := s.listeners[targetID]
	pendingCount := len(s.pending)
	s.mu.RUnlock()
	if targetSess == nil {
		writeRelayError(w, http.StatusNotFound, "target device is not connected to relay")
		return
	}
	if pendingCount >= maxPendingTunnels {
		writeRelayError(w, http.StatusServiceUnavailable, "relay pending tunnel capacity reached")
		return
	}

	sid := uuid.NewString()
	pt := &pendingTunnel{
		sessionID: sid,
		callerID:  callerID,
		targetID:  targetID,
		acceptCh:  make(chan net.Conn, 1),
	}
	s.mu.Lock()
	s.pending[sid] = pt
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, sid)
		s.mu.Unlock()
	}()

	if err := targetSess.send(controlFrame{
		Type:         "incoming",
		SessionID:    sid,
		FromDeviceID: callerID,
	}); err != nil {
		writeRelayError(w, http.StatusBadGateway, "failed to signal target device")
		return
	}

	var targetConn net.Conn
	select {
	case targetConn = <-pt.acceptCh:
	case <-r.Context().Done():
		return
	case <-time.After(8 * time.Second):
		writeRelayError(w, http.StatusGatewayTimeout, "timed out waiting for target device to accept relay tunnel")
		return
	}

	callerConn, err := hijackUpgrade(w, "bridge-relay-stream/1")
	if err != nil {
		_ = targetConn.Close()
		return
	}

	spliceBidirectional(callerConn, targetConn)
}

func (s *Server) handleAccept(w http.ResponseWriter, r *http.Request) {
	sid := strings.TrimSpace(r.URL.Query().Get("session"))
	if sid == "" {
		writeRelayError(w, http.StatusBadRequest, "missing session parameter")
		return
	}
	deviceID, err := s.authenticateRequest(r, "accept", sid)
	if err != nil {
		writeAuthError(w, err)
		return
	}

	s.mu.RLock()
	pt := s.pending[sid]
	s.mu.RUnlock()
	if pt == nil || pt.targetID != deviceID {
		writeRelayError(w, http.StatusNotFound, "pending relay session not found")
		return
	}

	targetConn, err := hijackUpgrade(w, "bridge-relay-stream/1")
	if err != nil {
		return
	}
	select {
	case pt.acceptCh <- targetConn:
	default:
		_ = targetConn.Close()
	}
}

func (s *Server) allowAuthAttempt(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil || host == "" {
		host = remoteAddr
	}
	now := time.Now().UnixNano()
	cutoff := now - time.Minute.Nanoseconds()

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.rateBuckets) > 4096 {
		for ip, ts := range s.rateBuckets {
			kept := ts[:0]
			for _, t := range ts {
				if t > cutoff {
					kept = append(kept, t)
				}
			}
			if len(kept) == 0 {
				delete(s.rateBuckets, ip)
			} else {
				s.rateBuckets[ip] = kept
			}
		}
	}
	prev := s.rateBuckets[host]
	kept := prev[:0]
	for _, ts := range prev {
		if ts > cutoff {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= maxRelayAuthPerMin {
		s.rateBuckets[host] = kept
		return false
	}
	s.rateBuckets[host] = append(kept, now)
	return true
}

func (s *Server) authenticateRequest(r *http.Request, expectedAction, expectedTarget string) (string, error) {
	if !s.allowAuthAttempt(r.RemoteAddr) {
		return "", errRateLimited
	}
	devID := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Bridge-Device-ID")))
	pubB64 := strings.TrimSpace(r.Header.Get("X-Bridge-PubKey"))
	tsStr := strings.TrimSpace(r.Header.Get("X-Bridge-Timestamp"))
	nonce := strings.TrimSpace(r.Header.Get("X-Bridge-Nonce"))
	sigB64 := strings.TrimSpace(r.Header.Get("X-Bridge-Signature"))

	if devID == "" || pubB64 == "" || tsStr == "" || nonce == "" || sigB64 == "" {
		return "", errors.New("missing relay authentication headers")
	}
	pubDER, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || crypto.FingerprintHexDER(pubDER) != devID {
		return "", errors.New("public key does not match claimed device ID")
	}
	tsMs, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return "", errors.New("invalid timestamp")
	}
	diff := time.Since(time.UnixMilli(tsMs))
	if diff < -maxClockSkew || diff > maxClockSkew {
		return "", errors.New("timestamp outside allowed window")
	}

	sigBytes, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return "", errors.New("invalid signature encoding")
	}
	payload := CanonicalAuthMessage(expectedAction, devID, expectedTarget, tsStr, nonce)
	if err := crypto.VerifySignature(pubB64, []byte(payload), sigBytes); err != nil {
		return "", err
	}

	// Replay guard.
	now := time.Now().UnixMilli()
	nonceKey := devID + ":" + nonce
	s.mu.Lock()
	if len(s.nonces) >= maxNonces/4 {
		cutoff := now - maxClockSkew.Milliseconds()
		for k, exp := range s.nonces {
			if exp < cutoff {
				delete(s.nonces, k)
			}
		}
	}
	if len(s.nonces) >= maxNonces {
		s.mu.Unlock()
		return "", errNonceLimit
	}
	if _, exists := s.nonces[nonceKey]; exists {
		s.mu.Unlock()
		return "", errors.New("replayed relay nonce rejected")
	}
	s.nonces[nonceKey] = now
	s.mu.Unlock()

	return devID, nil
}

func writeAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errRateLimited):
		writeRelayError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, errNonceLimit):
		writeRelayError(w, http.StatusServiceUnavailable, err.Error())
	default:
		writeRelayError(w, http.StatusUnauthorized, err.Error())
	}
}

// CanonicalAuthMessage produces the canonical signed string for relay control/tunnel requests.
func CanonicalAuthMessage(action, deviceID, targetID, tsMillis, nonce string) string {
	return fmt.Sprintf("bridge-relay-v1|%s|%s|%s|%s|%s", action, deviceID, targetID, tsMillis, nonce)
}

func hijackUpgrade(w http.ResponseWriter, proto string) (net.Conn, error) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		writeRelayError(w, http.StatusInternalServerError, "streaming upgrade unsupported")
		return nil, errors.New("http.Hijacker unsupported")
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	resp := fmt.Sprintf("HTTP/1.1 101 Switching Protocols\r\nUpgrade: %s\r\nConnection: Upgrade\r\n\r\n", proto)
	if _, err := conn.Write([]byte(resp)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return wrapBufferedConn(conn, brw.Reader), nil
}

func spliceBidirectional(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	copyHalf := func(dst, src net.Conn) {
		defer wg.Done()
		_, _ = io.Copy(dst, src)
		_ = dst.SetReadDeadline(time.Now())
		_ = dst.Close()
	}
	go copyHalf(a, b)
	go copyHalf(b, a)
	wg.Wait()
	_ = a.Close()
	_ = b.Close()
}

type bufferedConn struct {
	net.Conn
	r io.Reader
}

func (bc *bufferedConn) Read(p []byte) (int, error) {
	return bc.r.Read(p)
}

func wrapBufferedConn(conn net.Conn, br *bufio.Reader) net.Conn {
	if br != nil && br.Buffered() > 0 {
		rem := make([]byte, br.Buffered())
		n, _ := io.ReadFull(br, rem)
		return &bufferedConn{
			Conn: conn,
			r:    io.MultiReader(strings.NewReader(string(rem[:n])), conn),
		}
	}
	return conn
}

func writeRelayJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeRelayError(w http.ResponseWriter, code int, msg string) {
	writeRelayJSON(w, code, map[string]string{"error": msg})
}
