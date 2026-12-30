package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bridge-connect/bridge/core/internal/browse"
	"github.com/bridge-connect/bridge/core/internal/clipboard"
	"github.com/bridge-connect/bridge/core/internal/crypto"
	"github.com/bridge-connect/bridge/core/internal/discovery"
	"github.com/bridge-connect/bridge/core/internal/handoff"
	"github.com/bridge-connect/bridge/core/internal/inbox"
	"github.com/bridge-connect/bridge/core/internal/intel"
	"github.com/bridge-connect/bridge/core/internal/pairing"
	"github.com/bridge-connect/bridge/core/internal/storage"
	"github.com/bridge-connect/bridge/core/internal/transfer"
	"github.com/coder/websocket"
	"github.com/google/uuid"
)

const (
	maxJSONBodyBytes          = 2 * 1024 * 1024
	maxClipboardImageBodyBytes = 16 * 1024 * 1024
	maxClipboardImageRawBytes  = 8 * 1024 * 1024
	maxChunkBytes             = 8 * 1024 * 1024
)

// Event represents a real-time notification sent to the desktop/mobile UI.
type Event struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

// ClipboardPushPayload is sent over mTLS when pushing clipboard text, URLs, or images.
type ClipboardPushPayload struct {
	SenderDeviceID string `json:"senderDeviceId"`
	SenderName     string `json:"senderName"`
	Content        string `json:"content"`
	ContentType    string `json:"contentType"`
	ImageBase64    string `json:"imageBase64,omitempty"`
	MimeType       string `json:"mimeType,omitempty"`
	FileName       string `json:"fileName,omitempty"`
	SentAt         int64  `json:"sentAt"`
}

// MirroredNotification captures an incoming Android notification mirrored over mTLS.
type MirroredNotification struct {
	ID         string `json:"id"`
	DeviceID   string `json:"deviceId"`
	PeerName   string `json:"peerName"`
	AppPackage string `json:"appPackage"`
	AppName    string `json:"appName"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	OTPCode    string `json:"otpCode,omitempty"`
	PostedAt   int64  `json:"postedAt"`
	ReceivedAt int64  `json:"receivedAt"`
}

// Node hosts the TLS 1.3 HTTPS/WebSocket server and manages outbound chunked transfers.
type Node struct {
	mu           sync.RWMutex
	identity     *crypto.Identity
	store        *storage.Store
	pairing      *pairing.Manager
	clipboard    *clipboard.Manager
	inbox        *inbox.Service
	handoff      *handoff.Service
	browse       *browse.Service
	getSettings  func() storage.Settings
	osName       string
	listener     net.Listener
	httpServer   *http.Server
	boundAddr    string
	boundPort    int
	stagingDir   string
	emitEvent    func(Event)
	activeCancel map[string]context.CancelFunc
	lastEmit     map[string]time.Time
	peerClients  map[string]*http.Client
	wsConns      map[string]*websocket.Conn
	relayDial       func(ctx context.Context, deviceID string) (net.Conn, error)
	relayConns      chan net.Conn
	relayStop       chan struct{}
	batteryProvider func() (level int, charging bool, ok bool)
	mirroredNotifs  []MirroredNotification
}

// NewNode constructs a Bridge protocol server/client node.
func NewNode(
	identity *crypto.Identity,
	store *storage.Store,
	pairMgr *pairing.Manager,
	clipMgr *clipboard.Manager,
	inboxSvc *inbox.Service,
	handoffSvc *handoff.Service,
	stagingDir string,
	osName string,
	getSettings func() storage.Settings,
	emitEvent func(Event),
) *Node {
	return &Node{
		identity:     identity,
		store:        store,
		pairing:      pairMgr,
		clipboard:    clipMgr,
		inbox:        inboxSvc,
		handoff:      handoffSvc,
		getSettings:  getSettings,
		osName:       osName,
		stagingDir:   stagingDir,
		emitEvent:    emitEvent,
		activeCancel: make(map[string]context.CancelFunc),
		lastEmit:     make(map[string]time.Time),
		peerClients:  make(map[string]*http.Client),
		wsConns:      make(map[string]*websocket.Conn),
	}
}

// SetRelayDialer configures an optional zero-knowledge encrypted relay tunnel dialer.
func (n *Node) SetRelayDialer(fn func(ctx context.Context, deviceID string) (net.Conn, error)) {
	n.mu.Lock()
	n.relayDial = fn
	n.peerClients = make(map[string]*http.Client)
	n.mu.Unlock()
}

// SetBrowseService attaches the opt-in approved-folder remote browsing service.
func (n *Node) SetBrowseService(svc *browse.Service) {
	n.mu.Lock()
	n.browse = svc
	n.mu.Unlock()
}

// SetBatteryProvider attaches an optional host battery level/charging reader for /v1/health.
func (n *Node) SetBatteryProvider(fn func() (level int, charging bool, ok bool)) {
	n.mu.Lock()
	n.batteryProvider = fn
	n.mu.Unlock()
}

// AcceptRelayConn hands an accepted raw relay byte stream to the node's TLS 1.3 mTLS listener.
func (n *Node) AcceptRelayConn(rawConn net.Conn) {
	n.mu.RLock()
	ch := n.relayConns
	stop := n.relayStop
	n.mu.RUnlock()
	if ch == nil {
		_ = rawConn.Close()
		return
	}
	select {
	case ch <- rawConn:
	case <-stop:
		_ = rawConn.Close()
	default:
		_ = rawConn.Close()
	}
}

// Start binds the TLS 1.3 listener on listenAddr (e.g. ":53317" or "127.0.0.1:0").
func (n *Node) Start(listenAddr string) error {
	if err := os.MkdirAll(n.stagingDir, 0o700); err != nil {
		return fmt.Errorf("create staging dir: %w", err)
	}

	rawLn, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", listenAddr, err)
	}
	tlsLn := tls.NewListener(rawLn, n.identity.ServerTLSConfig())

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", n.handleHealth)
	mux.HandleFunc("POST /v1/pair/request", n.handlePairRequest)
	mux.HandleFunc("POST /v1/transfers/init", n.requireTrustedPeer(n.handleTransferInit))
	mux.HandleFunc("GET /v1/transfers/{id}/status", n.requireTrustedPeer(n.handleTransferStatus))
	mux.HandleFunc("PUT /v1/transfers/{id}/chunks/{itemIndex}/{chunkIndex}", n.requireTrustedPeer(n.handlePutChunk))
	mux.HandleFunc("POST /v1/transfers/{id}/commit", n.requireTrustedPeer(n.handleCommitTransfer))
	mux.HandleFunc("POST /v1/transfers/{id}/cancel", n.requireTrustedPeer(n.handlePeerCancel))
	mux.HandleFunc("POST /v1/clipboard", n.requireTrustedPeer(n.handleClipboardPush))
	mux.HandleFunc("POST /v1/handoff", n.requireTrustedPeer(n.handleHandoffPush))
	mux.HandleFunc("GET /v1/browse/roots", n.requireTrustedPeer(n.handleBrowseRoots))
	mux.HandleFunc("GET /v1/browse/{folderId}/list", n.requireTrustedPeer(n.handleBrowseList))
	mux.HandleFunc("GET /v1/browse/{folderId}/pull", n.requireTrustedPeer(n.handleBrowsePull))
	mux.HandleFunc("POST /v1/notifications", n.requireTrustedPeer(n.handleNotificationMirror))
	mux.HandleFunc("POST /v1/ping", n.requireTrustedPeer(n.handlePing))
	mux.HandleFunc("GET /v1/ws", n.requireTrustedPeer(n.handleWebSocket))

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		MaxHeaderBytes:    64 * 1024,
	}

	addr := rawLn.Addr().String()
	_, portStr, _ := net.SplitHostPort(addr)
	portNum, _ := strconv.Atoi(portStr)

	relayCh := make(chan net.Conn, 32)
	relayStop := make(chan struct{})

	n.mu.Lock()
	n.listener = tlsLn
	n.httpServer = srv
	n.boundAddr = addr
	n.boundPort = portNum
	n.relayConns = relayCh
	n.relayStop = relayStop
	n.mu.Unlock()

	go func() {
		_ = srv.Serve(tlsLn)
	}()
	relayTLS := tls.NewListener(&chanListener{ch: relayCh, stop: relayStop, addr: rawLn.Addr()}, n.identity.ServerTLSConfig())
	go func() {
		_ = srv.Serve(relayTLS)
	}()
	return nil
}

// Addr returns the bound listener address.
func (n *Node) Addr() string {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.boundAddr
}

// Port returns the bound TCP port.
func (n *Node) Port() int {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.boundPort
}

// Stop gracefully closes the HTTPS server and cancels active outbound transfers.
func (n *Node) Stop(ctx context.Context) error {
	n.mu.Lock()
	for id, cancel := range n.activeCancel {
		cancel()
		delete(n.activeCancel, id)
	}
	for id, ws := range n.wsConns {
		_ = ws.Close(websocket.StatusGoingAway, "node shutting down")
		delete(n.wsConns, id)
	}
	if n.relayStop != nil {
		select {
		case <-n.relayStop:
		default:
			close(n.relayStop)
		}
	}
	srv := n.httpServer
	n.mu.Unlock()

	if srv != nil {
		return srv.Shutdown(ctx)
	}
	return nil
}

// RestartListener shuts down only the HTTPS listener and binds listenAddr on a new port.
func (n *Node) RestartListener(ctx context.Context, listenAddr string) error {
	n.mu.RLock()
	srv := n.httpServer
	n.mu.RUnlock()
	if srv != nil {
		_ = srv.Shutdown(ctx)
	}
	return n.Start(listenAddr)
}

// InvalidatePeerClient removes cached HTTP clients for a peer (e.g. upon revocation).
func (n *Node) InvalidatePeerClient(deviceID string) {
	n.mu.Lock()
	delete(n.peerClients, deviceID)
	if ws, ok := n.wsConns[deviceID]; ok {
		_ = ws.Close(websocket.StatusPolicyViolation, "device revoked")
		delete(n.wsConns, deviceID)
	}
	n.mu.Unlock()
}

// ConnectedPeers returns device IDs with an active mTLS WebSocket connection to this node.
func (n *Node) ConnectedPeers() []string {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if len(n.wsConns) == 0 {
		return nil
	}
	out := make([]string, 0, len(n.wsConns))
	for id := range n.wsConns {
		out = append(out, id)
	}
	return out
}

func (n *Node) clientForPeer(peer storage.TrustedDevice) *http.Client {
	n.mu.Lock()
	defer n.mu.Unlock()
	if c, ok := n.peerClients[peer.DeviceID]; ok {
		return c
	}
	relayDial := n.relayDial
	peerID := peer.DeviceID
	c := &http.Client{
		Timeout: 60 * time.Second,
		Transport: &http.Transport{
			// Pin the peer's permanent 256-bit ECDSA P-256 SPKI fingerprint (DeviceID) so
			// routine leaf X.509 certificate renewals never break paired device connectivity.
			TLSClientConfig: n.identity.ClientTLSConfig(peer.DeviceID, ""),
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if strings.HasPrefix(addr, "relay.bridge.internal") {
					if relayDial == nil {
						return nil, errors.New("remote relay is not enabled")
					}
					return relayDial(ctx, peerID)
				}
				directTimeout := 2200 * time.Millisecond
				d := net.Dialer{Timeout: directTimeout}
				conn, err := d.DialContext(ctx, network, addr)
				if err == nil {
					return conn, nil
				}
				if relayDial != nil && n.getSettings().RemoteRelayEnabled {
					if rConn, rErr := relayDial(ctx, peerID); rErr == nil {
						return rConn, nil
					}
				}
				return nil, err
			},
			MaxIdleConnsPerHost: 8,
			MaxConnsPerHost:     8,
			IdleConnTimeout:     90 * time.Second,
		},
	}
	n.peerClients[peer.DeviceID] = c
	return c
}

type chanListener struct {
	ch   chan net.Conn
	stop chan struct{}
	addr net.Addr
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c, ok := <-l.ch:
		if !ok {
			return nil, net.ErrClosed
		}
		return c, nil
	case <-l.stop:
		return nil, net.ErrClosed
	}
}

func (l *chanListener) Close() error {
	select {
	case <-l.stop:
	default:
		close(l.stop)
	}
	return nil
}

func (l *chanListener) Addr() net.Addr {
	return l.addr
}

func (n *Node) requireTrustedPeer(next func(http.ResponseWriter, *http.Request, storage.TrustedDevice)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			writeJSONError(w, http.StatusUnauthorized, "mutual TLS client certificate required")
			return
		}
		peerCert := r.TLS.PeerCertificates[0]
		now := time.Now()
		if now.Before(peerCert.NotBefore) || now.After(peerCert.NotAfter) {
			writeJSONError(w, http.StatusUnauthorized, "peer certificate is expired or not yet valid")
			return
		}
		devID, certHash, pubKeyB64, err := crypto.ExtractDeviceIDFromCert(peerCert)
		if err != nil {
			writeJSONError(w, http.StatusUnauthorized, "invalid peer certificate: "+err.Error())
			return
		}
		peer, err := n.store.GetTrustedDevice(devID)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "trust lookup failed")
			return
		}
		if peer == nil || peer.Revoked {
			writeJSONError(w, http.StatusForbidden, "device is not trusted or has been revoked")
			return
		}
		if peer.PublicKeyB64 != "" && peer.PublicKeyB64 != pubKeyB64 {
			writeJSONError(w, http.StatusForbidden, "public key pin mismatch")
			return
		}
		// TLS 1.3 CertificateVerify + ExtractDeviceIDFromCert already proved possession
		// of the exact P-256 keypair bound to devID (SHA-256(SPKI)). If the peer rotated
		// its self-signed leaf certificate wrapper, advance the stored cert hash seamlessly.
		if !strings.EqualFold(peer.CertSHA256, certHash) {
			peer.CertSHA256 = certHash
			_ = n.store.RecordAuditLog("cert_pin_rotated", peer.DeviceID, "Updated rotated X.509 certificate pin for verified P-256 device key", "info")
		}

		// Update last seen IP/timestamp opportunistically.
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if host != "" && host != peer.LastIP {
			peer.LastIP = host
		}
		peer.LastSeenAt = time.Now().UnixMilli()
		_ = n.store.UpsertTrustedDevice(*peer)

		next(w, r, *peer)
	}
}

func (n *Node) handleHealth(w http.ResponseWriter, r *http.Request) {
	cfg := n.getSettings()
	info := discovery.HealthInfo{
		ProtocolVersion: "BRIDGE/1",
		DeviceID:        n.identity.DeviceID,
		Name:            cfg.DeviceName,
		OS:              n.osName,
		PublicKeyB64:    n.identity.PublicKeyBase64(),
		CertSHA256:      n.identity.CertSHA256,
		Port:            n.Port(),
	}
	n.mu.RLock()
	bp := n.batteryProvider
	n.mu.RUnlock()
	if bp != nil {
		if lvl, chg, ok := bp(); ok && lvl >= 0 && lvl <= 100 {
			info.BatteryLevel = &lvl
			info.Charging = &chg
		}
	}
	writeJSON(w, http.StatusOK, info)
}

func (n *Node) handlePing(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	var body struct {
		Reason string `json:"reason"`
	}
	_ = decodeJSONLimited(r.Body, &body)
	reason := strings.TrimSpace(body.Reason)
	if reason == "" {
		reason = "ring"
	}
	_ = n.store.RecordAuditLog("device_ping", peer.DeviceID, fmt.Sprintf("Ping (%s) received from %s", reason, peer.Name), "info")
	n.emit(Event{
		Type: "device:ping",
		Payload: map[string]string{
			"deviceId": peer.DeviceID,
			"peerName": peer.Name,
			"reason":   reason,
		},
	})
	cfg := n.getSettings()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"deviceId": n.identity.DeviceID,
		"name":     cfg.DeviceName,
	})
}

var otpDigitsOnlyRe = `0123456789`

func isValidOTP(code string) bool {
	if len(code) < 4 || len(code) > 8 {
		return false
	}
	for i := 0; i < len(code); i++ {
		if !strings.ContainsRune(otpDigitsOnlyRe, rune(code[i])) {
			return false
		}
	}
	return true
}

func (n *Node) handleNotificationMirror(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	cfg := n.getSettings()
	if !cfg.NotificationMirrorEnabled {
		writeJSONError(w, http.StatusForbidden, "notification mirroring is disabled on this device")
		return
	}
	var payload struct {
		AppPackage string `json:"appPackage"`
		AppName    string `json:"appName"`
		Title      string `json:"title"`
		Body       string `json:"body"`
		OTPCode    string `json:"otpCode"`
		PostedAt   int64  `json:"postedAt"`
	}
	if err := decodeJSONLimited(r.Body, &payload); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	title := strings.TrimSpace(payload.Title)
	body := strings.TrimSpace(payload.Body)
	if title == "" && body == "" {
		writeJSONError(w, http.StatusBadRequest, "empty notification")
		return
	}
	otp := strings.TrimSpace(payload.OTPCode)
	if !isValidOTP(otp) {
		otp = intel.ExtractOTP(title, body)
	}
	appName := strings.TrimSpace(payload.AppName)
	if appName == "" {
		appName = payload.AppPackage
	}
	if appName == "" {
		appName = "Phone"
	}
	postedAt := payload.PostedAt
	if postedAt <= 0 {
		postedAt = time.Now().UnixMilli()
	}
	notif := MirroredNotification{
		ID:         uuid.NewString(),
		DeviceID:   peer.DeviceID,
		PeerName:   peer.Name,
		AppPackage: strings.TrimSpace(payload.AppPackage),
		AppName:    appName,
		Title:      title,
		Body:       body,
		OTPCode:    otp,
		PostedAt:   postedAt,
		ReceivedAt: time.Now().UnixMilli(),
	}
	n.mu.Lock()
	n.mirroredNotifs = append([]MirroredNotification{notif}, n.mirroredNotifs...)
	if len(n.mirroredNotifs) > 50 {
		n.mirroredNotifs = n.mirroredNotifs[:50]
	}
	n.mu.Unlock()
	n.emit(Event{Type: "notification:received", Payload: notif})
	writeJSON(w, http.StatusOK, notif)
}

// ListMirroredNotifications returns the most recent mirrored notifications (newest first).
func (n *Node) ListMirroredNotifications() []MirroredNotification {
	n.mu.RLock()
	defer n.mu.RUnlock()
	out := make([]MirroredNotification, len(n.mirroredNotifs))
	copy(out, n.mirroredNotifs)
	return out
}

// DismissMirroredNotification removes a single mirrored notification by ID.
func (n *Node) DismissMirroredNotification(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for i, it := range n.mirroredNotifs {
		if it.ID == id {
			n.mirroredNotifs = append(n.mirroredNotifs[:i], n.mirroredNotifs[i+1:]...)
			return
		}
	}
}

// PingPeer sends an authenticated ping/ring alert to a trusted peer over mTLS.
func (n *Node) PingPeer(ctx context.Context, peer storage.TrustedDevice, addr, reason string) error {
	if strings.TrimSpace(reason) == "" {
		reason = "ring"
	}
	raw, _ := json.Marshal(map[string]string{"reason": reason})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+"/v1/ping", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.clientForPeer(peer).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("ping failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (n *Node) handlePairRequest(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !n.pairing.AllowAttempt(host) {
		writeJSONError(w, http.StatusTooManyRequests, "too many pairing attempts; try again later")
		return
	}

	var req pairing.PairRequest
	if err := decodeJSONLimited(r.Body, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Require a TLS 1.3 client certificate matching req.DeviceID, req.PublicKeyB64, and req.CertSHA256.
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		writeJSONError(w, http.StatusUnauthorized, "client TLS certificate required for pairing")
		return
	}
	certDevID, certHash, certPubB64, err := crypto.ExtractDeviceIDFromCert(r.TLS.PeerCertificates[0])
	if err != nil || certDevID != strings.ToLower(req.DeviceID) || !strings.EqualFold(certHash, req.CertSHA256) || certPubB64 != req.PublicKeyB64 {
		writeJSONError(w, http.StatusUnauthorized, "pairing identity does not match TLS certificate")
		return
	}

	cfg := n.getSettings()
	resp, sess, err := n.pairing.HandleIncomingRequest(req, host, cfg.DeviceName, n.osName)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	if resp.AutoApproved {
		_ = n.store.RecordAuditLog("pair_approved", sess.Peer.DeviceID, "Paired via QR/PIN with "+sess.Peer.Name, "info")
		n.emit(Event{Type: "device:paired", Payload: sess.Peer})
	} else {
		_ = n.store.RecordAuditLog("pair_pending", sess.Peer.DeviceID, "Pending SAS verification for "+sess.Peer.Name, "info")
		n.emit(Event{Type: "pair:pending", Payload: sess})
	}
	writeJSON(w, http.StatusOK, resp)
}

func (n *Node) handleTransferInit(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	var req transfer.InitRequest
	if err := decodeJSONLimited(r.Body, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := transfer.ValidateTransferID(req.TransferID); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.Items) == 0 || len(req.Items) > transfer.MaxManifestFiles {
		writeJSONError(w, http.StatusBadRequest, "invalid transfer manifest")
		return
	}

	// Resume check: if transfer already exists in SQLite for this peer, return current chunk bitmaps.
	existing, err := n.store.GetTransfer(req.TransferID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing != nil {
		if existing.PeerDeviceID != peer.DeviceID {
			writeJSONError(w, http.StatusForbidden, "transfer belongs to a different peer")
			return
		}
		writeJSON(w, http.StatusOK, transfer.InitResponse{
			TransferID: existing.ID,
			Status:     existing.Status,
			Items:      buildItemStatuses(existing.Items),
		})
		return
	}

	cfg := n.getSettings()
	policy := req.ConflictPolicy
	if policy == "" {
		policy = cfg.ConflictPolicy
	}

	var totalBytes int64
	items := make([]storage.TransferItem, 0, len(req.Items))
	stageRoot := filepath.Join(n.stagingDir, req.TransferID)
	if err := os.MkdirAll(stageRoot, 0o700); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "prepare staging directory failed")
		return
	}

	for idx, im := range req.Items {
		cleanRel, err := transfer.SanitizeRelativePath(im.RelPath)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("unsafe path %q: %v", im.RelPath, err))
			return
		}
		chunkSize := im.ChunkSize
		if chunkSize <= 0 || chunkSize > maxChunkBytes {
			chunkSize = transfer.DefaultChunkSize
		}
		totalChunks := transfer.ComputeChunkCount(im.SizeBytes, chunkSize)
		totalBytes += im.SizeBytes

		stageFile := filepath.Join(stageRoot, fmt.Sprintf("item-%d.bridgepart", idx))
		textContent := im.TextContent
		if req.Kind != "text" && req.Kind != "url" {
			// For binary items, textContent is an optional sender-provided searchable text
			// layer (e.g. on-device OCR). Bound and sanitise it; it is only ever indexed.
			textContent = intel.SanitizeIndexText(textContent)
		}
		items = append(items, storage.TransferItem{
			ID:             uuid.NewString(),
			TransferID:     req.TransferID,
			ItemIndex:      idx,
			RelPath:        filepath.ToSlash(cleanRel),
			SizeBytes:      im.SizeBytes,
			SHA256Expected: strings.ToLower(im.SHA256Expected),
			ChunkSize:      chunkSize,
			TotalChunks:    totalChunks,
			ChunkBitmap:    make([]byte, (totalChunks+7)/8),
			StagingPath:    stageFile,
			MimeType:       im.MimeType,
			TextContent:    textContent,
			Status:         "pending",
		})
	}

	autoAccept := peer.AutoAccept || cfg.AutoAcceptTrusted
	initialStatus := storage.StatusPendingApproval
	if autoAccept {
		initialStatus = storage.StatusInProgress
	}

	// Text/URL transfers auto-complete upon acceptance or immediately if autoAccept.
	now := time.Now().UnixMilli()
	tr := storage.TransferRecord{
		ID:             req.TransferID,
		Direction:      "receive",
		Kind:           req.Kind,
		PeerDeviceID:   peer.DeviceID,
		PeerName:       peer.Name,
		PeerAddr:       r.RemoteAddr,
		Status:         initialStatus,
		ConflictPolicy: policy,
		TotalBytes:     totalBytes,
		TotalFiles:     len(items),
		CreatedAt:      now,
		UpdatedAt:      now,
		Items:          items,
	}

	if err := n.store.CreateTransfer(tr); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if req.Kind == "text" || req.Kind == "url" {
		if autoAccept {
			for _, it := range tr.Items {
				_ = n.store.UpdateTransferItemFinal(it.ID, transfer.HashBytes([]byte(it.TextContent)), "", "completed")
			}
			_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusCompleted, tr.TotalBytes, "")
			tr.Status = storage.StatusCompleted
			tr.TransferredBytes = tr.TotalBytes
			if refreshed, err := n.store.GetTransfer(tr.ID); err == nil && refreshed != nil {
				tr = *refreshed
			}
		}
	}

	n.emit(Event{Type: "transfer:updated", Payload: tr})
	if tr.Status == storage.StatusCompleted {
		n.recordInboxTransfer(&tr)
	}
	if initialStatus == storage.StatusPendingApproval {
		n.emit(Event{Type: "transfer:incoming_approval", Payload: tr})
	}

	writeJSON(w, http.StatusOK, transfer.InitResponse{
		TransferID: tr.ID,
		Status:     tr.Status,
		Items:      buildItemStatuses(tr.Items),
	})
}

func (n *Node) handleTransferStatus(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	transferID := r.PathValue("id")
	if err := transfer.ValidateTransferID(transferID); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	tr, err := n.store.GetTransfer(transferID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if tr == nil {
		writeJSONError(w, http.StatusNotFound, "transfer not found")
		return
	}
	if tr.PeerDeviceID != peer.DeviceID {
		writeJSONError(w, http.StatusForbidden, "transfer belongs to another peer")
		return
	}
	writeJSON(w, http.StatusOK, transfer.StatusResponse{
		TransferID:       tr.ID,
		Status:           tr.Status,
		TransferredBytes: tr.TransferredBytes,
		TotalBytes:       tr.TotalBytes,
		ErrorMsg:         tr.ErrorMsg,
		Items:            buildItemStatuses(tr.Items),
	})
}

func (n *Node) handlePutChunk(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	transferID := r.PathValue("id")
	if err := transfer.ValidateTransferID(transferID); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	itemIdx, err := strconv.Atoi(r.PathValue("itemIndex"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid itemIndex")
		return
	}
	chunkIdx, err := strconv.Atoi(r.PathValue("chunkIndex"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid chunkIndex")
		return
	}

	tr, err := n.store.GetTransfer(transferID)
	if err != nil || tr == nil {
		writeJSONError(w, http.StatusNotFound, "transfer not found")
		return
	}
	if tr.PeerDeviceID != peer.DeviceID {
		writeJSONError(w, http.StatusForbidden, "transfer belongs to another peer")
		return
	}
	if tr.Status == storage.StatusRejected || tr.Status == storage.StatusCancelled {
		writeJSONError(w, http.StatusConflict, "transfer was rejected or cancelled")
		return
	}
	if tr.Status == storage.StatusPendingApproval {
		writeJSONError(w, http.StatusAccepted, "awaiting receiver approval")
		return
	}
	if itemIdx < 0 || itemIdx >= len(tr.Items) {
		writeJSONError(w, http.StatusBadRequest, "itemIndex out of range")
		return
	}
	item := tr.Items[itemIdx]
	if chunkIdx < 0 || chunkIdx >= item.TotalChunks {
		writeJSONError(w, http.StatusBadRequest, "chunkIndex out of range")
		return
	}

	limited := io.LimitReader(r.Body, item.ChunkSize+1)
	chunkData, err := io.ReadAll(limited)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "read chunk body failed")
		return
	}
	if int64(len(chunkData)) > item.ChunkSize {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "chunk exceeds negotiated size")
		return
	}

	expectedChunkHash := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Chunk-SHA256")))
	actualChunkHash := transfer.HashBytes(chunkData)
	if expectedChunkHash != "" && expectedChunkHash != actualChunkHash {
		writeJSONError(w, http.StatusUnprocessableEntity, "chunk sha256 mismatch")
		return
	}

	f, err := os.OpenFile(item.StagingPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "open staging file failed")
		return
	}
	offset := int64(chunkIdx) * item.ChunkSize
	if _, err := f.WriteAt(chunkData, offset); err != nil {
		f.Close()
		writeJSONError(w, http.StatusInternalServerError, "write chunk failed")
		return
	}
	_ = f.Close()

	_, receivedCount, err := n.store.MarkChunkReceived(tr.ID, itemIdx, chunkIdx, int64(len(chunkData)))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if receivedCount == item.TotalChunks || n.shouldEmitProgress(tr.ID) {
		if updated, err := n.store.GetTransfer(tr.ID); err == nil && updated != nil {
			n.emit(Event{Type: "transfer:updated", Payload: updated})
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"verified":       true,
		"receivedChunks": receivedCount,
		"totalChunks":    item.TotalChunks,
	})
}

func (n *Node) handleCommitTransfer(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	transferID := r.PathValue("id")
	if err := transfer.ValidateTransferID(transferID); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	tr, err := n.store.GetTransfer(transferID)
	if err != nil || tr == nil {
		writeJSONError(w, http.StatusNotFound, "transfer not found")
		return
	}
	if tr.PeerDeviceID != peer.DeviceID {
		writeJSONError(w, http.StatusForbidden, "transfer belongs to another peer")
		return
	}
	if tr.Status == storage.StatusCompleted {
		savedPaths := make([]string, 0, len(tr.Items))
		for _, item := range tr.Items {
			if item.FinalPath != "" {
				savedPaths = append(savedPaths, item.FinalPath)
			}
		}
		writeJSON(w, http.StatusOK, transfer.CommitResponse{
			TransferID: tr.ID,
			Status:     storage.StatusCompleted,
			SavedPaths: savedPaths,
		})
		return
	}
	if tr.Status != storage.StatusInProgress {
		writeJSONError(w, http.StatusConflict, "transfer cannot be committed in status: "+string(tr.Status))
		return
	}

	var commitReq transfer.CommitRequest
	if r.Body != nil {
		dec := json.NewDecoder(io.LimitReader(r.Body, maxJSONBodyBytes))
		if err := dec.Decode(&commitReq); err != nil && !errors.Is(err, io.EOF) {
			writeJSONError(w, http.StatusBadRequest, "invalid commit payload: "+err.Error())
			return
		}
	}
	commitDigests := make(map[int]string, len(commitReq.ItemDigests))
	for _, d := range commitReq.ItemDigests {
		if strings.TrimSpace(d.SHA256) != "" {
			commitDigests[d.ItemIndex] = strings.TrimSpace(d.SHA256)
		}
	}

	cfg := n.getSettings()
	savedPaths := make([]string, 0, len(tr.Items))

	for _, item := range tr.Items {
		if tr.Kind == "text" || tr.Kind == "url" {
			_ = n.store.UpdateTransferItemFinal(item.ID, transfer.HashBytes([]byte(item.TextContent)), "", "completed")
			continue
		}
		missing := transfer.MissingChunksFromBitmap(item.ChunkBitmap, item.TotalChunks)
		if len(missing) > 0 {
			writeJSONError(w, http.StatusConflict, fmt.Sprintf("item %d missing %d chunks", item.ItemIndex, len(missing)))
			return
		}
		if fi, err := os.Stat(item.StagingPath); err == nil && fi.Size() > item.SizeBytes {
			_ = os.Truncate(item.StagingPath, item.SizeBytes)
		}

		expectedSHA := item.SHA256Expected
		if commitSHA := commitDigests[item.ItemIndex]; commitSHA != "" {
			if expectedSHA != "" && !strings.EqualFold(expectedSHA, commitSHA) {
				_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusFailed, -1, "commit digest conflicts with manifest digest")
				writeJSONError(w, http.StatusUnprocessableEntity, "commit digest conflicts with manifest digest")
				return
			}
			expectedSHA = commitSHA
		}

		destPath, err := transfer.ResolveSafeDestination(cfg.DownloadDir, item.RelPath)
		if err != nil {
			_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusFailed, -1, err.Error())
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		res, err := transfer.PromoteStagedFile(item.StagingPath, destPath, expectedSHA, tr.ConflictPolicy)
		if err != nil {
			_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusFailed, -1, err.Error())
			writeJSONError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		actualSHA := expectedSHA
		if res.Status == "completed" {
			if h, err := transfer.FileSHA256(res.FinalPath); err == nil {
				actualSHA = h
			}
			savedPaths = append(savedPaths, res.FinalPath)
		}
		_ = n.store.UpdateTransferItemFinal(item.ID, actualSHA, res.FinalPath, res.Status)
	}

	_ = os.RemoveAll(filepath.Join(n.stagingDir, tr.ID))
	_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusCompleted, tr.TotalBytes, "")
	if updated, err := n.store.GetTransfer(tr.ID); err == nil && updated != nil {
		n.emit(Event{Type: "transfer:updated", Payload: updated})
		n.recordInboxTransfer(updated)
	}

	writeJSON(w, http.StatusOK, transfer.CommitResponse{
		TransferID: tr.ID,
		Status:     storage.StatusCompleted,
		SavedPaths: savedPaths,
	})
}

func (n *Node) handlePeerCancel(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	transferID := r.PathValue("id")
	if err := transfer.ValidateTransferID(transferID); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	tr, err := n.store.GetTransfer(transferID)
	if err != nil || tr == nil {
		writeJSONError(w, http.StatusNotFound, "transfer not found")
		return
	}
	if tr.PeerDeviceID != peer.DeviceID {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	_ = n.store.UpdateTransferStatus(transferID, storage.StatusCancelled, -1, "cancelled by sender")
	_ = os.RemoveAll(filepath.Join(n.stagingDir, transferID))
	if updated, err := n.store.GetTransfer(transferID); err == nil && updated != nil {
		n.emit(Event{Type: "transfer:updated", Payload: updated})
	}
	writeJSON(w, http.StatusOK, map[string]bool{"cancelled": true})
}

func (n *Node) handleClipboardPush(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	cfg := n.getSettings()
	if !cfg.ClipboardSync || !peer.AllowClipboard {
		writeJSONError(w, http.StatusForbidden, "clipboard sync disabled or not permitted for this device")
		return
	}
	var payload ClipboardPushPayload
	dec := json.NewDecoder(io.LimitReader(r.Body, maxClipboardImageBodyBytes))
	if err := dec.Decode(&payload); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	if payload.ContentType == "image" && payload.ImageBase64 != "" {
		rawImg, err := base64.StdEncoding.DecodeString(payload.ImageBase64)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid imageBase64")
			return
		}
		if len(rawImg) == 0 || len(rawImg) > maxClipboardImageRawBytes {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "clipboard image exceeds 8 MiB limit")
			return
		}
		mimeType, ext, ok := sniffClipboardImage(rawImg)
		if !ok {
			writeJSONError(w, http.StatusUnsupportedMediaType, "only PNG and JPEG clipboard images are supported")
			return
		}
		baseName := filepath.Base(strings.TrimSpace(payload.FileName))
		if baseName == "" || baseName == "." || baseName == "/" {
			baseName = fmt.Sprintf("clipboard-%d%s", time.Now().UnixMilli(), ext)
		}
		clipDir := filepath.Join(cfg.DownloadDir, "Clipboard")
		if err := os.MkdirAll(clipDir, 0o755); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		destPath, err := transfer.ResolveSafeDestination(clipDir, baseName)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := os.WriteFile(destPath, rawImg, 0o600); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		entry := storage.ClipboardEntry{
			ID:           uuid.NewString(),
			PeerDeviceID: peer.DeviceID,
			PeerName:     peer.Name,
			Direction:    "received",
			ContentType:  "image",
			Content:      destPath,
			SHA256:       transfer.HashBytes(rawImg),
			CreatedAt:    time.Now().UnixMilli(),
		}
		if err := n.store.AddClipboardEntry(entry); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		n.emit(Event{Type: "clipboard:image_received", Payload: map[string]any{
			"entry":    entry,
			"path":     destPath,
			"mimeType": mimeType,
		}})
		n.emit(Event{Type: "clipboard:received", Payload: entry})
		if n.inbox != nil {
			if it, err := n.inbox.IngestClipboard(entry, ""); err == nil {
				n.emit(Event{Type: "inbox:updated", Payload: it})
			}
		}
		writeJSON(w, http.StatusOK, entry)
		return
	}

	if strings.TrimSpace(payload.Content) == "" {
		writeJSONError(w, http.StatusBadRequest, "empty clipboard content")
		return
	}
	entry, err := n.clipboard.RecordRemoteAndStore(peer.DeviceID, peer.Name, payload.Content)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	n.emit(Event{Type: "clipboard:received", Payload: entry})
	if n.inbox != nil {
		if it, err := n.inbox.IngestClipboard(entry, ""); err == nil {
			n.emit(Event{Type: "inbox:updated", Payload: it})
		}
	}
	writeJSON(w, http.StatusOK, entry)
}

func sniffClipboardImage(data []byte) (mimeType, ext string, ok bool) {
	if len(data) >= 8 &&
		data[0] == 0x89 && data[1] == 0x50 && data[2] == 0x4E && data[3] == 0x47 &&
		data[4] == 0x0D && data[5] == 0x0A && data[6] == 0x1A && data[7] == 0x0A {
		return "image/png", ".png", true
	}
	if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return "image/jpeg", ".jpg", true
	}
	return "", "", false
}

func (n *Node) handleHandoffPush(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	if n.handoff == nil {
		writeJSONError(w, http.StatusNotImplemented, "handoff service unavailable")
		return
	}
	var pkg storage.HandoffPackage
	if err := decodeJSONLimited(r.Body, &pkg); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	pkg.SourceDeviceID = peer.DeviceID
	pkg.SourceDeviceName = peer.Name
	saved, err := n.handoff.AcceptIncoming(pkg)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	n.emit(Event{Type: "handoff:received", Payload: saved})
	writeJSON(w, http.StatusOK, saved)
}

func (n *Node) handleWebSocket(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	n.mu.Lock()
	n.wsConns[peer.DeviceID] = ws
	n.mu.Unlock()
	n.emit(Event{Type: "peer:presence", Payload: peer.DeviceID})

	defer func() {
		n.mu.Lock()
		delete(n.wsConns, peer.DeviceID)
		n.mu.Unlock()
		n.emit(Event{Type: "peer:presence", Payload: peer.DeviceID})
		ws.Close(websocket.StatusNormalClosure, "")
	}()

	for {
		_, _, err := ws.Read(r.Context())
		if err != nil {
			return
		}
	}
}

// RespondIncomingTransfer accepts or rejects a pending incoming transfer locally.
func (n *Node) RespondIncomingTransfer(transferID string, accept bool, policy storage.ConflictPolicy) (*storage.TransferRecord, error) {
	tr, err := n.store.GetTransfer(transferID)
	if err != nil || tr == nil {
		return nil, errors.New("transfer not found")
	}
	if !accept {
		_ = n.store.UpdateTransferStatus(transferID, storage.StatusRejected, -1, "rejected by user")
		_ = n.store.RecordAuditLog("transfer_rejected", tr.PeerDeviceID, "Rejected incoming transfer from "+tr.PeerName, "warning")
		_ = os.RemoveAll(filepath.Join(n.stagingDir, transferID))
		updated, _ := n.store.GetTransfer(transferID)
		if updated != nil {
			n.emit(Event{Type: "transfer:updated", Payload: updated})
		}
		return updated, nil
	}

	if policy != "" {
		_ = n.store.UpdateTransferConflictPolicy(transferID, policy)
	}
	_ = n.store.RecordAuditLog("transfer_accepted", tr.PeerDeviceID, "Accepted incoming transfer from "+tr.PeerName, "info")

	if tr.Kind == "text" || tr.Kind == "url" {
		for _, it := range tr.Items {
			_ = n.store.UpdateTransferItemFinal(it.ID, transfer.HashBytes([]byte(it.TextContent)), "", "completed")
		}
		_ = n.store.UpdateTransferStatus(transferID, storage.StatusCompleted, tr.TotalBytes, "")
	} else {
		_ = n.store.UpdateTransferStatus(transferID, storage.StatusInProgress, tr.TransferredBytes, "")
	}

	updated, _ := n.store.GetTransfer(transferID)
	if updated != nil {
		n.emit(Event{Type: "transfer:updated", Payload: updated})
		n.recordInboxTransfer(updated)
	}
	return updated, nil
}

func (n *Node) recordInboxTransfer(tr *storage.TransferRecord) {
	if n.inbox == nil || tr == nil || tr.Status != storage.StatusCompleted || tr.Direction != "receive" {
		return
	}
	mimeHints := make(map[int]string, len(tr.Items))
	for _, it := range tr.Items {
		mimeHints[it.ItemIndex] = it.MimeType
	}
	if added, err := n.inbox.IngestTransfer(tr, mimeHints); err == nil {
		for _, item := range added {
			n.emit(Event{Type: "inbox:updated", Payload: item})
		}
	}
}

// PairWithEndpoint initiates a pairing request over TLS 1.3 to addr.
// When qrPayload is non-nil, the single-use QR token and certificate pin are sent and verified automatically.
func (n *Node) PairWithEndpoint(ctx context.Context, addr string, qr *pairing.QRPayload, pin string) (pairing.PairResponse, error) {
	nonce, err := crypto.RandomNonceHex(16)
	if err != nil {
		return pairing.PairResponse{}, err
	}
	expectedID := ""
	expectedCert := ""
	qrToken := ""
	if qr != nil {
		expectedID = qr.DeviceID
		expectedCert = qr.CertSHA256
		qrToken = qr.PairingNonce
	}

	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: n.identity.ClientTLSConfig(expectedID, expectedCert),
		},
	}

	cfg := n.getSettings()
	reqBody := pairing.PairRequest{
		DeviceID:     n.identity.DeviceID,
		Name:         cfg.DeviceName,
		OS:           n.osName,
		PublicKeyB64: n.identity.PublicKeyBase64(),
		CertSHA256:   n.identity.CertSHA256,
		Nonce:        nonce,
		QRToken:      qrToken,
		PIN:          pin,
		Port:         n.Port(),
	}
	raw, _ := json.Marshal(reqBody)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+"/v1/pair/request", bytes.NewReader(raw))
	if err != nil {
		return pairing.PairResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return pairing.PairResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return pairing.PairResponse{}, fmt.Errorf("pairing rejected (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	var pairResp pairing.PairResponse
	if err := json.NewDecoder(resp.Body).Decode(&pairResp); err != nil {
		return pairing.PairResponse{}, err
	}
	if resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		return pairing.PairResponse{}, errors.New("peer presented no TLS certificate")
	}
	certDevID, certHash, certPubB64, err := crypto.ExtractDeviceIDFromCert(resp.TLS.PeerCertificates[0])
	if err != nil || certDevID != strings.ToLower(pairResp.DeviceID) || !strings.EqualFold(certHash, pairResp.CertSHA256) || certPubB64 != pairResp.PublicKeyB64 {
		return pairing.PairResponse{}, errors.New("peer TLS certificate does not match pairing response")
	}

	sas, err := crypto.DeriveSAS(n.identity.DeviceID, pairResp.DeviceID, nonce, pairResp.Nonce)
	if err != nil {
		return pairing.PairResponse{}, err
	}
	pairResp.SAS = sas

	host, portStr, _ := net.SplitHostPort(addr)
	portNum, _ := strconv.Atoi(portStr)

	now := time.Now().UnixMilli()
	peer := storage.TrustedDevice{
		DeviceID:     pairResp.DeviceID,
		Name:         pairResp.Name,
		OS:           pairResp.OS,
		PublicKeyB64: pairResp.PublicKeyB64,
		CertSHA256:   pairResp.CertSHA256,
		LastIP:       host,
		Port:         portNum,
		PairedAt:     now,
		LastSeenAt:   now,
	}
	if qr != nil || pairResp.AutoApproved {
		if err := n.store.UpsertTrustedDevice(peer); err != nil {
			return pairing.PairResponse{}, err
		}
		n.emit(Event{Type: "device:paired", Payload: peer})
		return pairResp, nil
	}

	sess, err := n.pairing.RegisterPendingSession(peer, sas, nonce, pairResp.Nonce)
	if err != nil {
		return pairing.PairResponse{}, err
	}
	pairResp.SessionID = sess.SessionID
	_ = n.store.RecordAuditLog("pair_pending", peer.DeviceID, "Pending initiator SAS verification for "+peer.Name, "info")
	n.emit(Event{Type: "pair:pending", Payload: sess})
	return pairResp, nil
}

// SendFiles creates a persistent resumable transfer and streams chunks in the background.
func (n *Node) SendFiles(ctx context.Context, peer storage.TrustedDevice, addr string, paths []string, chunkSize int64) (*storage.TransferRecord, error) {
	if chunkSize <= 0 {
		chunkSize = transfer.DefaultChunkSize
	}
	specs, kind, err := transfer.ScanLocalPathsFast(paths)
	if err != nil {
		return nil, err
	}
	if len(specs) == 0 {
		return nil, errors.New("no files found to send")
	}

	cfg := n.getSettings()
	trID := uuid.NewString()
	now := time.Now().UnixMilli()

	var totalBytes int64
	items := make([]storage.TransferItem, 0, len(specs))
	for idx, sp := range specs {
		totalChunks := transfer.ComputeChunkCount(sp.SizeBytes, chunkSize)
		totalBytes += sp.SizeBytes
		items = append(items, storage.TransferItem{
			ID:             uuid.NewString(),
			TransferID:     trID,
			ItemIndex:      idx,
			RelPath:        sp.RelPath,
			SourcePath:     sp.SourcePath,
			SizeBytes:      sp.SizeBytes,
			SHA256Expected: sp.SHA256,
			ChunkSize:      chunkSize,
			TotalChunks:    totalChunks,
			ChunkBitmap:    make([]byte, (totalChunks+7)/8),
			MimeType:       sp.MimeType,
			Status:         "queued",
		})
	}

	tr := storage.TransferRecord{
		ID:             trID,
		Direction:      "send",
		Kind:           kind,
		PeerDeviceID:   peer.DeviceID,
		PeerName:       peer.Name,
		PeerAddr:       addr,
		Status:         storage.StatusQueued,
		ConflictPolicy: cfg.ConflictPolicy,
		TotalBytes:     totalBytes,
		TotalFiles:     len(items),
		CreatedAt:      now,
		UpdatedAt:      now,
		Items:          items,
	}

	if err := n.store.CreateTransfer(tr); err != nil {
		return nil, err
	}
	n.emit(Event{Type: "transfer:updated", Payload: tr})

	go n.runOutboundTransfer(context.Background(), tr.ID, peer)
	return &tr, nil
}

// SendText sends plain text or a URL immediately to a trusted peer.
func (n *Node) SendText(ctx context.Context, peer storage.TrustedDevice, addr, text string) (*storage.TransferRecord, error) {
	kind := "text"
	if clipboard.ClassifyContent(text) == "url" {
		kind = "url"
	}
	trID := uuid.NewString()
	now := time.Now().UnixMilli()
	data := []byte(text)
	hash := transfer.HashBytes(data)

	tr := storage.TransferRecord{
		ID:             trID,
		Direction:      "send",
		Kind:           kind,
		PeerDeviceID:   peer.DeviceID,
		PeerName:       peer.Name,
		PeerAddr:       addr,
		Status:         storage.StatusInProgress,
		ConflictPolicy: storage.ConflictRename,
		TotalBytes:     int64(len(data)),
		TotalFiles:     1,
		CreatedAt:      now,
		UpdatedAt:      now,
		Items: []storage.TransferItem{
			{
				ID:             uuid.NewString(),
				TransferID:     trID,
				ItemIndex:      0,
				RelPath:        "message.txt",
				SizeBytes:      int64(len(data)),
				SHA256Expected: hash,
				ChunkSize:      transfer.DefaultChunkSize,
				TotalChunks:    1,
				ChunkBitmap:    make([]byte, 1),
				MimeType:       "text/plain; charset=utf-8",
				TextContent:    text,
				Status:         "queued",
			},
		},
	}
	if err := n.store.CreateTransfer(tr); err != nil {
		return nil, err
	}
	if err := n.sendInitAndCommitText(ctx, &tr, peer); err != nil {
		_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusFailed, 0, err.Error())
		tr.Status = storage.StatusFailed
		tr.ErrorMsg = err.Error()
		n.emit(Event{Type: "transfer:updated", Payload: tr})
		return &tr, err
	}
	updated, _ := n.store.GetTransfer(tr.ID)
	return updated, nil
}

// ResumeOutboundTransfer resumes a paused or failed outbound transfer from missing chunks.
func (n *Node) ResumeOutboundTransfer(transferID string) error {
	tr, err := n.store.GetTransfer(transferID)
	if err != nil || tr == nil {
		return errors.New("transfer not found")
	}
	peer, err := n.store.GetTrustedDevice(tr.PeerDeviceID)
	if err != nil || peer == nil || peer.Revoked {
		return errors.New("peer is unavailable or revoked")
	}
	_ = n.store.UpdateTransferStatus(transferID, storage.StatusInProgress, -1, "")
	go n.runOutboundTransfer(context.Background(), transferID, *peer)
	return nil
}

// PauseOutboundTransfer stops an active outbound transfer cleanly while preserving chunk bitmaps.
func (n *Node) PauseOutboundTransfer(transferID string) error {
	n.mu.Lock()
	cancel, ok := n.activeCancel[transferID]
	n.mu.Unlock()
	if ok {
		cancel()
	}
	_ = n.store.UpdateTransferStatus(transferID, storage.StatusPaused, -1, "")
	if updated, err := n.store.GetTransfer(transferID); err == nil && updated != nil {
		n.emit(Event{Type: "transfer:updated", Payload: updated})
	}
	return nil
}

// CancelOutboundTransfer cancels an active transfer locally and notifies the peer.
func (n *Node) CancelOutboundTransfer(ctx context.Context, transferID string) error {
	n.mu.Lock()
	cancel, ok := n.activeCancel[transferID]
	n.mu.Unlock()
	if ok {
		cancel()
	}
	tr, err := n.store.GetTransfer(transferID)
	if err != nil || tr == nil {
		return errors.New("transfer not found")
	}
	if peer, err := n.store.GetTrustedDevice(tr.PeerDeviceID); err == nil && peer != nil && tr.PeerAddr != "" {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+tr.PeerAddr+"/v1/transfers/"+transferID+"/cancel", nil)
		_, _ = n.clientForPeer(*peer).Do(req)
	}
	_ = n.store.UpdateTransferStatus(transferID, storage.StatusCancelled, -1, "cancelled")
	if updated, err := n.store.GetTransfer(transferID); err == nil && updated != nil {
		n.emit(Event{Type: "transfer:updated", Payload: updated})
	}
	return nil
}

// PushClipboard sends clipboard content to a trusted peer that allows clipboard sync.
func (n *Node) PushClipboard(ctx context.Context, peer storage.TrustedDevice, addr, content string) (storage.ClipboardEntry, error) {
	if !peer.AllowClipboard {
		return storage.ClipboardEntry{}, errors.New("clipboard permission disabled for peer")
	}
	cfg := n.getSettings()
	payload := ClipboardPushPayload{
		SenderDeviceID: n.identity.DeviceID,
		SenderName:     cfg.DeviceName,
		Content:        content,
		ContentType:    clipboard.ClassifyContent(content),
		SentAt:         time.Now().UnixMilli(),
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+"/v1/clipboard", bytes.NewReader(raw))
	if err != nil {
		return storage.ClipboardEntry{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.clientForPeer(peer).Do(req)
	if err != nil {
		return storage.ClipboardEntry{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return storage.ClipboardEntry{}, fmt.Errorf("clipboard push rejected (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return n.clipboard.RecordLocalSent(peer.DeviceID, peer.Name, content)
}

// PushClipboardImage sends a PNG/JPEG clipboard image (up to 8 MiB) over mTLS to a trusted peer.
func (n *Node) PushClipboardImage(ctx context.Context, peer storage.TrustedDevice, addr string, imgBytes []byte, mimeType, fileName string) (storage.ClipboardEntry, error) {
	if !peer.AllowClipboard {
		return storage.ClipboardEntry{}, errors.New("clipboard permission disabled for peer")
	}
	if len(imgBytes) == 0 || len(imgBytes) > maxClipboardImageRawBytes {
		return storage.ClipboardEntry{}, errors.New("clipboard image must be between 1 byte and 8 MiB")
	}
	sniffed, ext, ok := sniffClipboardImage(imgBytes)
	if !ok {
		return storage.ClipboardEntry{}, errors.New("unsupported clipboard image format (PNG/JPEG only)")
	}
	if mimeType == "" {
		mimeType = sniffed
	}
	if strings.TrimSpace(fileName) == "" {
		fileName = fmt.Sprintf("clipboard-%d%s", time.Now().UnixMilli(), ext)
	}
	cfg := n.getSettings()
	payload := ClipboardPushPayload{
		SenderDeviceID: n.identity.DeviceID,
		SenderName:     cfg.DeviceName,
		Content:        fileName,
		ContentType:    "image",
		ImageBase64:    base64.StdEncoding.EncodeToString(imgBytes),
		MimeType:       mimeType,
		FileName:       fileName,
		SentAt:         time.Now().UnixMilli(),
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+"/v1/clipboard", bytes.NewReader(raw))
	if err != nil {
		return storage.ClipboardEntry{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.clientForPeer(peer).Do(req)
	if err != nil {
		return storage.ClipboardEntry{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return storage.ClipboardEntry{}, fmt.Errorf("clipboard image push rejected (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	entry := storage.ClipboardEntry{
		ID:           uuid.NewString(),
		PeerDeviceID: peer.DeviceID,
		PeerName:     peer.Name,
		Direction:    "sent",
		ContentType:  "image",
		Content:      fileName,
		SHA256:       transfer.HashBytes(imgBytes),
		CreatedAt:    time.Now().UnixMilli(),
	}
	_ = n.store.AddClipboardEntry(entry)
	return entry, nil
}

// SendHandoff transmits a validated HandoffPackage over pinned mTLS to a paired peer.
func (n *Node) SendHandoff(ctx context.Context, peer storage.TrustedDevice, addr string, pkg storage.HandoffPackage) (storage.HandoffPackage, error) {
	raw, err := json.Marshal(pkg)
	if err != nil {
		return storage.HandoffPackage{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+"/v1/handoff", bytes.NewReader(raw))
	if err != nil {
		return storage.HandoffPackage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.clientForPeer(peer).Do(req)
	if err != nil {
		return storage.HandoffPackage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return storage.HandoffPackage{}, fmt.Errorf("handoff rejected (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return pkg, nil
}

func (n *Node) sendInitAndCommitText(ctx context.Context, tr *storage.TransferRecord, peer storage.TrustedDevice) error {
	client := n.clientForPeer(peer)
	initResp, err := n.callInit(ctx, client, tr)
	if err != nil {
		return err
	}
	if initResp.Status == storage.StatusPendingApproval {
		if err := n.waitPeerApproval(ctx, client, tr.PeerAddr, tr.ID); err != nil {
			return err
		}
	}
	return n.callCommit(ctx, client, tr.PeerAddr, tr.ID, nil)
}

func (n *Node) runOutboundTransfer(parentCtx context.Context, transferID string, peer storage.TrustedDevice) {
	ctx, cancel := context.WithCancel(parentCtx)
	n.mu.Lock()
	n.activeCancel[transferID] = cancel
	n.mu.Unlock()

	defer func() {
		cancel()
		n.mu.Lock()
		delete(n.activeCancel, transferID)
		n.mu.Unlock()
	}()

	tr, err := n.store.GetTransfer(transferID)
	if err != nil || tr == nil {
		return
	}

	client := n.clientForPeer(peer)
	_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusInProgress, -1, "")

	initResp, err := n.callInit(ctx, client, tr)
	if err != nil {
		if ctx.Err() == nil {
			_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusFailed, -1, err.Error())
			if updated, _ := n.store.GetTransfer(tr.ID); updated != nil {
				n.emit(Event{Type: "transfer:updated", Payload: updated})
			}
		}
		return
	}

	if initResp.Status == storage.StatusPendingApproval {
		_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusPendingApproval, -1, "")
		if updated, _ := n.store.GetTransfer(tr.ID); updated != nil {
			n.emit(Event{Type: "transfer:updated", Payload: updated})
		}
		if err := n.waitPeerApproval(ctx, client, tr.PeerAddr, tr.ID); err != nil {
			if ctx.Err() == nil {
				_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusFailed, -1, err.Error())
				if updated, _ := n.store.GetTransfer(tr.ID); updated != nil {
					n.emit(Event{Type: "transfer:updated", Payload: updated})
				}
			}
			return
		}
		// Refresh missing chunk bitmap after approval.
		st, err := n.callStatus(ctx, client, tr.PeerAddr, tr.ID)
		if err == nil {
			initResp.Items = st.Items
		}
	}

	_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusInProgress, -1, "")
	missingMap := make(map[int][]int, len(initResp.Items))
	for _, st := range initResp.Items {
		missingMap[st.ItemIndex] = st.MissingChunks
	}

	startTime := time.Now()
	var sessionBytes atomic.Int64
	var dbMu sync.Mutex
	digests := make([]transfer.CommitItemDigest, 0, len(tr.Items))

	failTransfer := func(err error) {
		if ctx.Err() == nil && err != nil {
			_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusFailed, -1, err.Error())
			if updated, _ := n.store.GetTransfer(tr.ID); updated != nil {
				n.emit(Event{Type: "transfer:updated", Payload: updated})
			}
		}
	}

	const chunkWorkers = 4
	for _, item := range tr.Items {
		missing, ok := missingMap[item.ItemIndex]
		if !ok {
			missing = transfer.MissingChunksFromBitmap(item.ChunkBitmap, item.TotalChunks)
		}

		var hashWg sync.WaitGroup
		var computedSHA string
		var hashErr error
		if item.SHA256Expected == "" {
			hashWg.Add(1)
			go func(srcPath string) {
				defer hashWg.Done()
				computedSHA, hashErr = transfer.FileSHA256(srcPath)
			}(item.SourcePath)
		} else {
			computedSHA = item.SHA256Expected
		}

		if len(missing) > 0 {
			workerCtx, cancelWorkers := context.WithCancel(ctx)
			chunkJobs := make(chan int, len(missing))
			for _, idx := range missing {
				chunkJobs <- idx
			}
			close(chunkJobs)

			var firstErr error
			var errMu sync.Mutex
			setErr := func(err error) {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
					cancelWorkers()
				}
				errMu.Unlock()
			}

			nWorkers := chunkWorkers
			if len(missing) < nWorkers {
				nWorkers = len(missing)
			}
			var wg sync.WaitGroup
			for w := 0; w < nWorkers; w++ {
				wg.Add(1)
				go func(it storage.TransferItem) {
					defer wg.Done()
					for chunkIdx := range chunkJobs {
						if workerCtx.Err() != nil {
							return
						}
						chunkData, chunkSHA, err := transfer.ReadFileChunk(it.SourcePath, chunkIdx, it.ChunkSize, it.SizeBytes)
						if err != nil {
							setErr(err)
							return
						}
						if err := n.putChunkWithRetry(workerCtx, client, tr.PeerAddr, tr.ID, it.ItemIndex, chunkIdx, chunkData, chunkSHA); err != nil {
							setErr(err)
							return
						}
						dbMu.Lock()
						_, _, _ = n.store.MarkChunkReceived(tr.ID, it.ItemIndex, chunkIdx, int64(len(chunkData)))
						dbMu.Unlock()
						totalNow := sessionBytes.Add(int64(len(chunkData)))
						if chunkIdx == it.TotalChunks-1 || n.shouldEmitProgress(tr.ID) {
							elapsed := time.Since(startTime).Seconds()
							speed := int64(0)
							if elapsed > 0.05 {
								speed = int64(float64(totalNow) / elapsed)
							}
							if updated, err := n.store.GetTransfer(tr.ID); err == nil && updated != nil {
								updated.SpeedBytesPerSec = speed
								n.emit(Event{Type: "transfer:updated", Payload: updated})
							}
						}
					}
				}(item)
			}
			wg.Wait()
			cancelWorkers()
			if firstErr != nil {
				hashWg.Wait()
				failTransfer(firstErr)
				return
			}
		}

		hashWg.Wait()
		if hashErr != nil {
			failTransfer(hashErr)
			return
		}
		if computedSHA != "" {
			digests = append(digests, transfer.CommitItemDigest{
				ItemIndex: item.ItemIndex,
				SHA256:    computedSHA,
			})
		}
	}

	if err := n.callCommit(ctx, client, tr.PeerAddr, tr.ID, digests); err != nil {
		failTransfer(err)
		return
	}

	_ = n.store.UpdateTransferStatus(tr.ID, storage.StatusCompleted, tr.TotalBytes, "")
	if updated, err := n.store.GetTransfer(tr.ID); err == nil && updated != nil {
		n.emit(Event{Type: "transfer:updated", Payload: updated})
	}
}

func (n *Node) callInit(ctx context.Context, client *http.Client, tr *storage.TransferRecord) (transfer.InitResponse, error) {
	cfg := n.getSettings()
	reqItems := make([]transfer.ItemManifest, 0, len(tr.Items))
	for _, it := range tr.Items {
		reqItems = append(reqItems, transfer.ItemManifest{
			ItemIndex:      it.ItemIndex,
			RelPath:        it.RelPath,
			SizeBytes:      it.SizeBytes,
			SHA256Expected: it.SHA256Expected,
			ChunkSize:      it.ChunkSize,
			TotalChunks:    it.TotalChunks,
			MimeType:       it.MimeType,
			TextContent:    it.TextContent,
		})
	}
	payload := transfer.InitRequest{
		TransferID:     tr.ID,
		SenderDeviceID: n.identity.DeviceID,
		SenderName:     cfg.DeviceName,
		Kind:           tr.Kind,
		ConflictPolicy: tr.ConflictPolicy,
		Items:          reqItems,
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+tr.PeerAddr+"/v1/transfers/init", bytes.NewReader(raw))
	if err != nil {
		return transfer.InitResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return transfer.InitResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return transfer.InitResponse{}, fmt.Errorf("init failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var out transfer.InitResponse
	err = json.NewDecoder(resp.Body).Decode(&out)
	return out, err
}

func (n *Node) callStatus(ctx context.Context, client *http.Client, addr, transferID string) (transfer.StatusResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+addr+"/v1/transfers/"+transferID+"/status", nil)
	if err != nil {
		return transfer.StatusResponse{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return transfer.StatusResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return transfer.StatusResponse{}, fmt.Errorf("status failed (%d)", resp.StatusCode)
	}
	var out transfer.StatusResponse
	err = json.NewDecoder(resp.Body).Decode(&out)
	return out, err
}

func (n *Node) waitPeerApproval(ctx context.Context, client *http.Client, addr, transferID string) error {
	ticker := time.NewTicker(600 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.Now().Add(5 * time.Minute)
	for {
		if time.Now().After(deadline) {
			return errors.New("receiver approval timed out")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			st, err := n.callStatus(ctx, client, addr, transferID)
			if err != nil {
				continue
			}
			switch st.Status {
			case storage.StatusInProgress, storage.StatusCompleted:
				return nil
			case storage.StatusRejected:
				return errors.New("transfer rejected by receiver")
			case storage.StatusCancelled:
				return errors.New("transfer cancelled")
			}
		}
	}
}

func (n *Node) putChunkWithRetry(ctx context.Context, client *http.Client, addr, transferID string, itemIdx, chunkIdx int, data []byte, shaHex string) error {
	url := fmt.Sprintf("https://%s/v1/transfers/%s/chunks/%d/%d", addr, transferID, itemIdx, chunkIdx)
	var lastErr error
	backoff := 200 * time.Millisecond
	for attempt := 0; attempt < 4; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(data))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("X-Chunk-SHA256", shaHex)
		resp, err := client.Do(req)
		if err == nil {
			bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return nil
			}
			lastErr = fmt.Errorf("chunk %d rejected (%d): %s", chunkIdx, resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
			if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusConflict {
				return lastErr
			}
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
			backoff *= 2
		}
	}
	return lastErr
}

func (n *Node) callCommit(ctx context.Context, client *http.Client, addr, transferID string, digests []transfer.CommitItemDigest) error {
	var body io.Reader
	if len(digests) > 0 {
		raw, _ := json.Marshal(transfer.CommitRequest{ItemDigests: digests})
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+"/v1/transfers/"+transferID+"/commit", body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("commit failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (n *Node) shouldEmitProgress(transferID string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := time.Now()
	if prev, ok := n.lastEmit[transferID]; ok && now.Sub(prev) < 120*time.Millisecond {
		return false
	}
	n.lastEmit[transferID] = now
	return true
}

func (n *Node) emit(ev Event) {
	if n.emitEvent != nil {
		n.emitEvent(ev)
	}
}

func buildItemStatuses(items []storage.TransferItem) []transfer.ItemStatus {
	out := make([]transfer.ItemStatus, 0, len(items))
	for _, it := range items {
		out = append(out, transfer.ItemStatus{
			ItemIndex:     it.ItemIndex,
			Status:        it.Status,
			MissingChunks: transfer.MissingChunksFromBitmap(it.ChunkBitmap, it.TotalChunks),
			ReceivedCount: it.ReceivedChunks,
			TotalChunks:   it.TotalChunks,
		})
	}
	return out
}

func decodeJSONLimited(r io.Reader, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r, maxJSONBodyBytes))
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid json payload: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (n *Node) handleBrowseRoots(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	if n.browse == nil {
		writeJSON(w, http.StatusOK, map[string]any{"roots": []browse.RemoteFolderRoot{}})
		return
	}
	roots, err := n.browse.RootsForPeer(peer.DeviceID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"roots": roots})
}

func (n *Node) handleBrowseList(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	if n.browse == nil {
		writeJSONError(w, http.StatusNotFound, "remote browsing unavailable")
		return
	}
	folderID := r.PathValue("folderId")
	subPath := r.URL.Query().Get("subPath")
	listing, err := n.browse.ListDirectory(peer.DeviceID, folderID, subPath)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, listing)
}

func (n *Node) handleBrowsePull(w http.ResponseWriter, r *http.Request, peer storage.TrustedDevice) {
	if n.browse == nil {
		writeJSONError(w, http.StatusNotFound, "remote browsing unavailable")
		return
	}
	folderID := r.PathValue("folderId")
	relPath := r.URL.Query().Get("relPath")
	canonFile, displayName, sizeBytes, err := n.browse.ResolveFileForPull(peer.DeviceID, folderID, relPath)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	sha, err := transfer.FileSHA256(canonFile)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "compute sha256 failed")
		return
	}
	f, err := os.Open(canonFile)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "open file failed")
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(sizeBytes, 10))
	w.Header().Set("X-Bridge-SHA256", sha)
	w.Header().Set("X-Bridge-Filename", url.PathEscape(displayName))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

// BrowsePeerRoots queries a paired peer over mTLS for its approved shared folder roots.
func (n *Node) BrowsePeerRoots(ctx context.Context, peer storage.TrustedDevice, addr string) ([]browse.RemoteFolderRoot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+addr+"/v1/browse/roots", nil)
	if err != nil {
		return nil, err
	}
	resp, err := n.clientForPeer(peer).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("browse roots failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var wrapper struct {
		Roots []browse.RemoteFolderRoot `json:"roots"`
	}
	if err := decodeJSONLimited(resp.Body, &wrapper); err != nil {
		return nil, err
	}
	return wrapper.Roots, nil
}

// BrowsePeerFolder lists files and subdirectories inside an approved remote folder on a paired peer.
func (n *Node) BrowsePeerFolder(ctx context.Context, peer storage.TrustedDevice, addr, folderID, subPath string) (browse.RemoteFolderListing, error) {
	u := fmt.Sprintf("https://%s/v1/browse/%s/list?subPath=%s", addr, url.PathEscape(folderID), url.QueryEscape(subPath))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return browse.RemoteFolderListing{}, err
	}
	resp, err := n.clientForPeer(peer).Do(req)
	if err != nil {
		return browse.RemoteFolderListing{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return browse.RemoteFolderListing{}, fmt.Errorf("browse folder failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var listing browse.RemoteFolderListing
	if err := decodeJSONLimited(resp.Body, &listing); err != nil {
		return browse.RemoteFolderListing{}, err
	}
	return listing, nil
}

// PullPeerFile downloads a single file from a peer's approved shared folder over mTLS,
// verifies its SHA-256 digest, saves it to DownloadDir, and ingests it into Bridge Inbox.
func (n *Node) PullPeerFile(ctx context.Context, peer storage.TrustedDevice, addr, folderID, relPath string) (storage.InboxItem, error) {
	cleanRel, err := transfer.SanitizeRelativePath(filepath.Base(strings.TrimSpace(relPath)))
	if err != nil {
		return storage.InboxItem{}, err
	}
	u := fmt.Sprintf("https://%s/v1/browse/%s/pull?relPath=%s", addr, url.PathEscape(folderID), url.QueryEscape(relPath))
	pullClient := *n.clientForPeer(peer)
	pullClient.Timeout = 0 // allow large streaming downloads bounded by ctx
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return storage.InboxItem{}, err
	}
	resp, err := pullClient.Do(req)
	if err != nil {
		return storage.InboxItem{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return storage.InboxItem{}, fmt.Errorf("pull rejected (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	expectedSHA := strings.ToLower(strings.TrimSpace(resp.Header.Get("X-Bridge-SHA256")))
	cfg := n.getSettings()
	destRoot := cfg.DownloadDir
	if strings.HasPrefix(destRoot, "~/") {
		if home, hErr := os.UserHomeDir(); hErr == nil {
			destRoot = filepath.Join(home, destRoot[2:])
		}
	}
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		return storage.InboxItem{}, err
	}
	if err := os.MkdirAll(n.stagingDir, 0o700); err != nil {
		return storage.InboxItem{}, err
	}

	stagePath := filepath.Join(n.stagingDir, "pull-"+uuid.NewString()+".bridgepart")
	stageFile, err := os.OpenFile(stagePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return storage.InboxItem{}, err
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(stageFile, hasher), resp.Body)
	_ = stageFile.Close()
	if copyErr != nil {
		_ = os.Remove(stagePath)
		return storage.InboxItem{}, copyErr
	}
	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA != "" && actualSHA != expectedSHA {
		_ = os.Remove(stagePath)
		return storage.InboxItem{}, errors.New("SHA-256 verification failed on pulled file")
	}

	targetPath, err := transfer.ResolveSafeDestination(destRoot, cleanRel)
	if err != nil {
		_ = os.Remove(stagePath)
		return storage.InboxItem{}, err
	}
	commitRes, err := transfer.PromoteStagedFile(stagePath, targetPath, actualSHA, cfg.ConflictPolicy)
	if err != nil {
		_ = os.Remove(stagePath)
		return storage.InboxItem{}, err
	}
	_ = os.Remove(stagePath)

	_ = n.store.RecordAuditLog("remote_file_pulled", peer.DeviceID, fmt.Sprintf("Pulled %q from %s", filepath.Base(commitRes.FinalPath), peer.Name), "info")

	tr := &storage.TransferRecord{
		ID:               "pull-" + uuid.NewString(),
		Direction:        "receive",
		Kind:             "file",
		PeerDeviceID:     peer.DeviceID,
		PeerName:         peer.Name,
		PeerAddr:         addr,
		Status:           storage.StatusCompleted,
		TotalBytes:       written,
		TransferredBytes: written,
		TotalFiles:       1,
		Items: []storage.TransferItem{{
			ItemIndex:      0,
			RelPath:        filepath.Base(commitRes.FinalPath),
			SizeBytes:      written,
			SHA256Expected: actualSHA,
			SHA256Actual:   actualSHA,
			FinalPath:      commitRes.FinalPath,
			Status:         "completed",
		}},
	}
	if n.inbox != nil {
		added, iErr := n.inbox.IngestTransfer(tr, nil)
		if iErr == nil && len(added) > 0 {
			n.emit(Event{Type: "inbox:updated", Payload: added[0]})
			return added[0], nil
		}
	}
	return storage.InboxItem{
		Title:     filepath.Base(commitRes.FinalPath),
		LocalPath: commitRes.FinalPath,
		SizeBytes: written,
		SHA256:    actualSHA,
	}, nil
}
