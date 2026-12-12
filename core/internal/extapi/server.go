package extapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bridge-connect/bridge/core/internal/storage"
)

const DefaultLoopbackPort = 53318

// Config reports the active loopback Extension API endpoint and bearer token to the local UI.
type Config struct {
	Endpoint string `json:"endpoint"`
	Port     int    `json:"port"`
	Token    string `json:"token"`
	Running  bool   `json:"running"`
}

// HandoffHandler dispatches a validated browser-extension handoff to a paired device.
type HandoffHandler func(ctx context.Context, deviceID, contentType, title, rawURL, selectedText, note string, tags []string) (storage.HandoffPackage, error)

// InboxHandler saves a browser-extension capture directly into the local Bridge Inbox.
type InboxHandler func(title, body string, tags []string) (storage.InboxItem, error)

// Server exposes a strictly loopback-only (127.0.0.1) Bearer-authenticated HTTP API
// for the Bridge Manifest V3 browser extension, rejecting all web page Origins.
type Server struct {
	mu          sync.RWMutex
	store       *storage.Store
	getSettings func() storage.Settings
	onHandoff   HandoffHandler
	onInbox     InboxHandler

	token      string
	listener   net.Listener
	httpServer *http.Server
	boundPort  int
}

// NewServer constructs a loopback extension bridge server.
func NewServer(
	store *storage.Store,
	getSettings func() storage.Settings,
	onHandoff HandoffHandler,
	onInbox InboxHandler,
) (*Server, error) {
	s := &Server{
		store:       store,
		getSettings: getSettings,
		onHandoff:   onHandoff,
		onInbox:     onInbox,
	}
	tok, err := s.loadOrCreateToken()
	if err != nil {
		return nil, err
	}
	s.token = tok
	return s, nil
}

// Start binds strictly to 127.0.0.1 on port (0 = ephemeral test port; <=0 defaults to 53318 with ephemeral fallback).
func (s *Server) Start(port int) error {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil && port == DefaultLoopbackPort {
		// Fall back to an ephemeral loopback port if 53318 is already taken by another local instance.
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		return fmt.Errorf("bind loopback extension api: %w", err)
	}
	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	boundPort, _ := strconv.Atoi(portStr)

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/ext/status", s.handleStatus)
	mux.HandleFunc("/v1/ext/handoff", s.handleHandoff)
	mux.HandleFunc("/v1/ext/inbox", s.handleInbox)

	srv := &http.Server{
		Handler:           s.guardMiddleware(mux),
		ReadHeaderTimeout: 5 * time.Second,
		MaxHeaderBytes:    32 * 1024,
	}

	s.mu.Lock()
	s.listener = ln
	s.httpServer = srv
	s.boundPort = boundPort
	s.mu.Unlock()

	go func() { _ = srv.Serve(ln) }()
	return nil
}

// Stop closes the loopback HTTP server cleanly.
func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	srv := s.httpServer
	s.httpServer = nil
	s.listener = nil
	s.boundPort = 0
	s.mu.Unlock()
	if srv != nil {
		return srv.Shutdown(ctx)
	}
	return nil
}

// GetConfig returns the current loopback URL, port, and bearer token.
func (s *Server) GetConfig() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ep := ""
	if s.boundPort > 0 {
		ep = fmt.Sprintf("http://127.0.0.1:%d", s.boundPort)
	}
	return Config{
		Endpoint: ep,
		Port:     s.boundPort,
		Token:    s.token,
		Running:  s.boundPort > 0,
	}
}

// RotateToken generates and persists a fresh 256-bit bearer token, invalidating the old one immediately.
func (s *Server) RotateToken() (Config, error) {
	tok, err := generateHexToken(32)
	if err != nil {
		return Config{}, err
	}
	if err := s.store.SetKV("browser_ext_token", tok); err != nil {
		return Config{}, err
	}
	s.mu.Lock()
	s.token = tok
	s.mu.Unlock()
	_ = s.store.RecordAuditLog("extension_token_rotated", "local", "Rotated local browser extension bearer token", "info")
	return s.GetConfig(), nil
}

func (s *Server) loadOrCreateToken() (string, error) {
	existing, err := s.store.GetKV("browser_ext_token")
	if err == nil && len(existing) >= 48 {
		return existing, nil
	}
	tok, err := generateHexToken(32)
	if err != nil {
		return "", err
	}
	if err := s.store.SetKV("browser_ext_token", tok); err != nil {
		return "", err
	}
	return tok, nil
}

func (s *Server) guardMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Enforce loopback peer IP even if misconfigured behind a forwarder.
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || !net.ParseIP(host).IsLoopback() {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "loopback connections only"})
			return
		}

		// Block all normal website Origins to prevent drive-by localhost CSRF/DNS-rebinding attacks.
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" {
			if !isAllowedExtensionOrigin(origin) {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "disallowed browser origin"})
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
		const prefix = "Bearer "
		if !strings.HasPrefix(authHdr, prefix) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing bearer token"})
			return
		}
		supplied := strings.TrimSpace(strings.TrimPrefix(authHdr, prefix))
		s.mu.RLock()
		expected := s.token
		s.mu.RUnlock()
		if len(supplied) == 0 || subtle.ConstantTimeCompare([]byte(supplied), []byte(expected)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid extension token"})
			return
		}

		next.ServeHTTP(w, r)
	})
}

func isAllowedExtensionOrigin(origin string) bool {
	return strings.HasPrefix(origin, "chrome-extension://") ||
		strings.HasPrefix(origin, "moz-extension://") ||
		strings.HasPrefix(origin, "safari-web-extension://")
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	peers, err := s.store.ListTrustedDevices(false)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	type devView struct {
		DeviceID string `json:"deviceId"`
		Name     string `json:"name"`
		OS       string `json:"os"`
	}
	devs := make([]devView, 0, len(peers))
	for _, p := range peers {
		devs = append(devs, devView{
			DeviceID: p.DeviceID,
			Name:     p.Name,
			OS:       p.OS,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deviceName": s.getSettings().DeviceName,
		"devices":    devs,
	})
}

func (s *Server) handleHandoff(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		TargetDeviceID string   `json:"targetDeviceId"`
		Title          string   `json:"title"`
		URL            string   `json:"url"`
		SelectedText   string   `json:"selectedText"`
		Note           string   `json:"note"`
		Tags           []string `json:"tags"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	cleanURL := strings.TrimSpace(req.URL)
	if cleanURL != "" && !isSafeHTTPURL(cleanURL) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "only http:// and https:// URLs are supported"})
		return
	}
	if strings.TrimSpace(req.TargetDeviceID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "targetDeviceId is required"})
		return
	}
	contentType := "context"
	if cleanURL != "" {
		contentType = "url"
	}
	tags := append([]string{"browser-ext"}, req.Tags...)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	pkg, err := s.onHandoff(ctx, req.TargetDeviceID, contentType, req.Title, cleanURL, req.SelectedText, req.Note, tags)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	_ = s.store.RecordAuditLog("extension_handoff", req.TargetDeviceID, fmt.Sprintf("Sent browser extension handoff %q", pkg.Title), "info")
	writeJSON(w, http.StatusOK, pkg)
}

func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Title        string   `json:"title"`
		URL          string   `json:"url"`
		SelectedText string   `json:"selectedText"`
		Note         string   `json:"note"`
		Tags         []string `json:"tags"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	cleanURL := strings.TrimSpace(req.URL)
	if cleanURL != "" && !isSafeHTTPURL(cleanURL) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "only http:// and https:// URLs are supported"})
		return
	}
	var parts []string
	if cleanURL != "" {
		parts = append(parts, cleanURL)
	}
	if strings.TrimSpace(req.SelectedText) != "" {
		parts = append(parts, strings.TrimSpace(req.SelectedText))
	}
	if strings.TrimSpace(req.Note) != "" {
		parts = append(parts, strings.TrimSpace(req.Note))
	}
	body := strings.Join(parts, "\n\n")
	if body == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "nothing to save"})
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = cleanURL
		if title == "" {
			title = "Browser Capture"
		}
	}
	tags := append([]string{"browser-ext"}, req.Tags...)
	item, err := s.onInbox(title, body, tags)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	_ = s.store.RecordAuditLog("extension_inbox_capture", "local", fmt.Sprintf("Saved browser capture %q to Inbox", item.Title), "info")
	writeJSON(w, http.StatusOK, item)
}

func isSafeHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme == "http" || scheme == "https"
}

func generateHexToken(byteLen int) (string, error) {
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", errors.New("generate extension token failed")
	}
	return hex.EncodeToString(buf), nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
