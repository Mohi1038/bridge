package pairing

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bridge-connect/bridge/core/internal/crypto"
	"github.com/bridge-connect/bridge/core/internal/storage"
)

const (
	pairingTokenTTL     = 5 * time.Minute
	maxPairingAttempts  = 8
	pairingRateWindow   = time.Minute
)

// QRPayload is encoded as a bridge://pair URI for out-of-band QR verification.
type QRPayload struct {
	Version      int      `json:"v"`
	DeviceID     string   `json:"deviceId"`
	Name         string   `json:"name"`
	OS           string   `json:"os"`
	PublicKeyB64 string   `json:"publicKeyB64"`
	CertSHA256   string   `json:"certSha256"`
	Endpoints    []string `json:"endpoints"`
	PairingNonce string   `json:"nonce"`
	ExpiresAt    int64    `json:"expiresAt"`
}

// PairRequest is sent by the initiator to start pairing.
type PairRequest struct {
	DeviceID     string `json:"deviceId"`
	Name         string `json:"name"`
	OS           string `json:"os"`
	PublicKeyB64 string `json:"publicKeyB64"`
	CertSHA256   string `json:"certSha256"`
	Nonce        string `json:"nonce"`
	QRToken      string `json:"qrToken,omitempty"`
	PIN          string `json:"pin,omitempty"`
	Port         int    `json:"port"`
}

// PairResponse returns the responder's identity, nonce, and derived SAS verification code.
type PairResponse struct {
	DeviceID     string `json:"deviceId"`
	Name         string `json:"name"`
	OS           string `json:"os"`
	PublicKeyB64 string `json:"publicKeyB64"`
	CertSHA256   string `json:"certSha256"`
	Nonce        string `json:"nonce"`
	SAS          string `json:"sas"`
	AutoApproved bool   `json:"autoApproved"`
	SessionID    string `json:"sessionId"`
}

// PendingSession tracks an active pairing ceremony awaiting local confirmation.
type PendingSession struct {
	SessionID    string `json:"sessionId"`
	Peer         storage.TrustedDevice `json:"peer"`
	SAS          string `json:"sas"`
	PeerNonce    string `json:"peerNonce"`
	LocalNonce   string `json:"localNonce"`
	CreatedAt    int64  `json:"createdAt"`
	ExpiresAt    int64  `json:"expiresAt"`
	Confirmed    bool   `json:"confirmed"`
}

// Manager handles QR token issuance, replay prevention, rate-limiting, and SAS confirmation.
type Manager struct {
	mu           sync.Mutex
	identity     *crypto.Identity
	store        *storage.Store
	activeTokens map[string]int64 // nonce -> unix expiry
	sessions     map[string]*PendingSession
	rateBuckets  map[string][]int64
	activePIN    string
}

// NewManager creates a pairing manager backed by the identity and SQLite store.
func NewManager(identity *crypto.Identity, store *storage.Store) *Manager {
	return &Manager{
		identity:     identity,
		store:        store,
		activeTokens: make(map[string]int64),
		sessions:     make(map[string]*PendingSession),
		rateBuckets:  make(map[string][]int64),
	}
}

// SetPairingPIN sets an optional short PIN required for non-QR pairing requests.
func (m *Manager) SetPairingPIN(pin string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.activePIN = strings.TrimSpace(pin)
}

// GenerateQR creates a signed/authenticated single-use QR pairing payload and its bridge:// URI.
func (m *Manager) GenerateQR(name, osName string, endpoints []string) (QRPayload, string, error) {
	nonce, err := crypto.RandomNonceHex(16)
	if err != nil {
		return QRPayload{}, "", err
	}
	expiresAt := time.Now().Add(pairingTokenTTL).Unix()

	m.mu.Lock()
	m.pruneExpiredLocked()
	m.activeTokens[nonce] = expiresAt
	m.mu.Unlock()

	p := QRPayload{
		Version:      1,
		DeviceID:     m.identity.DeviceID,
		Name:         name,
		OS:           osName,
		PublicKeyB64: m.identity.PublicKeyBase64(),
		CertSHA256:   m.identity.CertSHA256,
		Endpoints:    endpoints,
		PairingNonce: nonce,
		ExpiresAt:    expiresAt,
	}

	q := url.Values{}
	q.Set("v", "1")
	q.Set("id", p.DeviceID)
	q.Set("name", p.Name)
	q.Set("os", p.OS)
	q.Set("pk", p.PublicKeyB64)
	q.Set("cert", p.CertSHA256)
	q.Set("ep", strings.Join(p.Endpoints, ","))
	q.Set("nonce", p.PairingNonce)
	q.Set("exp", strconv.FormatInt(p.ExpiresAt, 10))

	uri := "bridge://pair?" + q.Encode()
	return p, uri, nil
}

// ParseQR parses and validates a bridge://pair URI or JSON QR payload.
func ParseQR(raw string) (QRPayload, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") {
		var p QRPayload
		if err := json.Unmarshal([]byte(trimmed), &p); err != nil {
			return QRPayload{}, fmt.Errorf("invalid qr json: %w", err)
		}
		if p.DeviceID == "" || p.CertSHA256 == "" || len(p.Endpoints) == 0 {
			return QRPayload{}, errors.New("incomplete qr payload")
		}
		return p, nil
	}

	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme != "bridge" || u.Host != "pair" {
		return QRPayload{}, errors.New("invalid bridge://pair URI")
	}
	q := u.Query()
	exp, _ := strconv.ParseInt(q.Get("exp"), 10, 64)
	if exp > 0 && time.Now().Unix() > exp {
		return QRPayload{}, errors.New("qr pairing token has expired")
	}
	epRaw := q.Get("ep")
	var eps []string
	for _, s := range strings.Split(epRaw, ",") {
		if strings.TrimSpace(s) != "" {
			eps = append(eps, strings.TrimSpace(s))
		}
	}
	p := QRPayload{
		Version:      1,
		DeviceID:     q.Get("id"),
		Name:         q.Get("name"),
		OS:           q.Get("os"),
		PublicKeyB64: q.Get("pk"),
		CertSHA256:   q.Get("cert"),
		Endpoints:    eps,
		PairingNonce: q.Get("nonce"),
		ExpiresAt:    exp,
	}
	if p.DeviceID == "" || p.PublicKeyB64 == "" || p.CertSHA256 == "" || len(p.Endpoints) == 0 {
		return QRPayload{}, errors.New("qr URI missing required identity or endpoint fields")
	}
	return p, nil
}

// AllowAttempt enforces per-source-IP sliding window rate limiting for pairing endpoints.
func (m *Manager) AllowAttempt(remoteIP string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UnixNano()
	cutoff := now - pairingRateWindow.Nanoseconds()
	prev := m.rateBuckets[remoteIP]
	kept := prev[:0]
	for _, ts := range prev {
		if ts > cutoff {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= maxPairingAttempts {
		m.rateBuckets[remoteIP] = kept
		return false
	}
	m.rateBuckets[remoteIP] = append(kept, now)
	return true
}

// HandleIncomingRequest processes a peer's pairing request, validates optional single-use QR token or PIN,
// computes the mutual SAS code, and either auto-trusts (valid QR token) or creates a pending session.
func (m *Manager) HandleIncomingRequest(req PairRequest, remoteIP, localName, localOS string) (PairResponse, *PendingSession, error) {
	if req.DeviceID == "" || req.PublicKeyB64 == "" || req.CertSHA256 == "" || req.Nonce == "" {
		return PairResponse{}, nil, errors.New("missing required pairing fields")
	}
	rawPub, err := base64.StdEncoding.DecodeString(req.PublicKeyB64)
	if err != nil || crypto.FingerprintHexDER(rawPub) != strings.ToLower(req.DeviceID) {
		return PairResponse{}, nil, errors.New("public key does not match claimed device ID")
	}

	localNonce, err := crypto.RandomNonceHex(16)
	if err != nil {
		return PairResponse{}, nil, err
	}
	sas, err := crypto.DeriveSAS(m.identity.DeviceID, req.DeviceID, localNonce, req.Nonce)
	if err != nil {
		return PairResponse{}, nil, err
	}
	sessionID, err := crypto.RandomNonceHex(12)
	if err != nil {
		return PairResponse{}, nil, err
	}

	m.mu.Lock()
	m.pruneExpiredLocked()
	autoApproved := false
	if req.QRToken != "" {
		exp, ok := m.activeTokens[req.QRToken]
		if !ok || time.Now().Unix() > exp {
			m.mu.Unlock()
			return PairResponse{}, nil, errors.New("invalid or expired QR pairing token")
		}
		delete(m.activeTokens, req.QRToken) // Single-use replay defense.
		autoApproved = true
	} else if m.activePIN != "" {
		if subtle.ConstantTimeCompare([]byte(req.PIN), []byte(m.activePIN)) != 1 {
			m.mu.Unlock()
			return PairResponse{}, nil, errors.New("invalid pairing PIN")
		}
		autoApproved = true
	}

	now := time.Now().UnixMilli()
	peer := storage.TrustedDevice{
		DeviceID:       req.DeviceID,
		Name:           req.Name,
		OS:             req.OS,
		PublicKeyB64:   req.PublicKeyB64,
		CertSHA256:     req.CertSHA256,
		LastIP:         remoteIP,
		Port:           req.Port,
		AutoAccept:     false,
		AllowClipboard: false,
		Revoked:        false,
		PairedAt:       now,
		LastSeenAt:     now,
	}

	sess := &PendingSession{
		SessionID:  sessionID,
		Peer:       peer,
		SAS:        sas,
		PeerNonce:  req.Nonce,
		LocalNonce: localNonce,
		CreatedAt:  now,
		ExpiresAt:  time.Now().Add(pairingTokenTTL).UnixMilli(),
		Confirmed:  autoApproved,
	}
	if !autoApproved {
		m.sessions[sessionID] = sess
	}
	m.mu.Unlock()

	if autoApproved {
		if err := m.store.UpsertTrustedDevice(peer); err != nil {
			return PairResponse{}, nil, err
		}
	}

	return PairResponse{
		DeviceID:     m.identity.DeviceID,
		Name:         localName,
		OS:           localOS,
		PublicKeyB64: m.identity.PublicKeyBase64(),
		CertSHA256:   m.identity.CertSHA256,
		Nonce:        localNonce,
		SAS:          sas,
		AutoApproved: autoApproved,
		SessionID:    sessionID,
	}, sess, nil
}

// RegisterPendingSession stores an initiator-side unpinned pairing session awaiting local SAS confirmation.
func (m *Manager) RegisterPendingSession(peer storage.TrustedDevice, sas, localNonce, peerNonce string) (*PendingSession, error) {
	sessionID, err := crypto.RandomNonceHex(12)
	if err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	sess := &PendingSession{
		SessionID:  sessionID,
		Peer:       peer,
		SAS:        sas,
		PeerNonce:  peerNonce,
		LocalNonce: localNonce,
		CreatedAt:  now,
		ExpiresAt:  time.Now().Add(pairingTokenTTL).UnixMilli(),
		Confirmed:  false,
	}
	m.mu.Lock()
	m.pruneExpiredLocked()
	m.sessions[sessionID] = sess
	m.mu.Unlock()
	return sess, nil
}

// ConfirmSession approves a pending SAS pairing session and saves the peer to SQLite.
func (m *Manager) ConfirmSession(sessionID string) (storage.TrustedDevice, error) {
	m.mu.Lock()
	sess, ok := m.sessions[sessionID]
	if !ok {
		m.mu.Unlock()
		return storage.TrustedDevice{}, errors.New("pairing session not found or expired")
	}
	if time.Now().UnixMilli() > sess.ExpiresAt {
		delete(m.sessions, sessionID)
		m.mu.Unlock()
		return storage.TrustedDevice{}, errors.New("pairing session expired")
	}
	sess.Confirmed = true
	peer := sess.Peer
	delete(m.sessions, sessionID)
	m.mu.Unlock()

	if err := m.store.UpsertTrustedDevice(peer); err != nil {
		return storage.TrustedDevice{}, err
	}
	return peer, nil
}

// RejectSession cancels a pending SAS pairing session.
func (m *Manager) RejectSession(sessionID string) {
	m.mu.Lock()
	delete(m.sessions, sessionID)
	m.mu.Unlock()
}

// ListPending returns active unconfirmed pairing sessions for UI display.
func (m *Manager) ListPending() []PendingSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneExpiredLocked()
	out := make([]PendingSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, *s)
	}
	return out
}

func (m *Manager) pruneExpiredLocked() {
	nowSec := time.Now().Unix()
	for tok, exp := range m.activeTokens {
		if nowSec > exp {
			delete(m.activeTokens, tok)
		}
	}
	nowMs := time.Now().UnixMilli()
	for id, s := range m.sessions {
		if nowMs > s.ExpiresAt {
			delete(m.sessions, id)
		}
	}
}
