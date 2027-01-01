package webshare

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bridge-connect/bridge/core/internal/discovery"
	"github.com/bridge-connect/bridge/core/internal/inbox"
	"github.com/bridge-connect/bridge/core/internal/intel"
	"github.com/bridge-connect/bridge/core/internal/storage"
	"github.com/bridge-connect/bridge/core/internal/transfer"
	"github.com/google/uuid"
)

const (
	ModeDownload = "download"
	ModeReceive  = "receive"

	maxUploadBytes   = 4 << 30 // 4 GiB per browser drop request
	maxSharedFiles   = 200
	maxTTLMinutes    = 7 * 24 * 60
	defaultTTLMinute = 30
)

// ShareFileItem describes a single downloadable file inside a temporary share link.
type ShareFileItem struct {
	Index     int    `json:"index"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	SHA256    string `json:"sha256"`
	MimeType  string `json:"mimeType"`
	localPath string
}

// CreateShareInput configures a new expiring LAN share link or browser receiver dropbox.
type CreateShareInput struct {
	Mode        string   `json:"mode"` // "download" | "receive"
	Title       string   `json:"title"`
	Paths       []string `json:"paths"`
	TextContent string   `json:"textContent"`
	PIN         string   `json:"pin"`
	TTLMinutes  int      `json:"ttlMinutes"`
	MaxUses     int      `json:"maxUses"` // 0 = unlimited until expiry
}

// ShareLink represents an active or historical temporary LAN link.
type ShareLink struct {
	ID          string          `json:"id"`
	Token       string          `json:"token"`
	Mode        string          `json:"mode"`
	Title       string          `json:"title"`
	URL         string          `json:"url"`
	AllURLs     []string        `json:"allUrls"`
	HasPIN      bool            `json:"hasPin"`
	Files       []ShareFileItem `json:"files"`
	TextContent string          `json:"textContent,omitempty"`
	MaxUses     int             `json:"maxUses"`
	UsedCount   int             `json:"usedCount"`
	ExpiresAt   int64           `json:"expiresAt"`
	Revoked     bool            `json:"revoked"`
	CreatedAt   int64           `json:"createdAt"`

	pinSalt []byte
	pinHash [32]byte
}

// IsActive reports whether the link can still be accessed.
func (l *ShareLink) IsActive(nowMs int64) bool {
	if l == nil || l.Revoked || nowMs >= l.ExpiresAt {
		return false
	}
	if l.MaxUses > 0 && l.UsedCount >= l.MaxUses {
		return false
	}
	return true
}

// Service manages on-demand expiring LAN share links and browser-based file receiving.
// When zero active links exist, the TCP listener is closed so no LAN HTTP port remains open.
type Service struct {
	mu          sync.Mutex
	store       *storage.Store
	inboxSvc    *inbox.Service
	getSettings func() storage.Settings
	emit        func(evType string, payload any)
	bindHost    string // "" for all interfaces, "127.0.0.1" for loopback tests

	cookieSecret [32]byte
	linksByID    map[string]*ShareLink
	linksByToken map[string]*ShareLink
	pinAttempts  map[string][]time.Time

	listener   net.Listener
	httpServer *http.Server
	boundPort  int
	stopJan    chan struct{}
}

// NewService constructs an on-demand temporary LAN web-share manager.
func NewService(
	store *storage.Store,
	inboxSvc *inbox.Service,
	getSettings func() storage.Settings,
	emit func(evType string, payload any),
	bindHost string,
) *Service {
	var secret [32]byte
	_, _ = rand.Read(secret[:])
	return &Service{
		store:        store,
		inboxSvc:     inboxSvc,
		getSettings:  getSettings,
		emit:         emit,
		bindHost:     bindHost,
		cookieSecret: secret,
		linksByID:    make(map[string]*ShareLink),
		linksByToken: make(map[string]*ShareLink),
		pinAttempts:  make(map[string][]time.Time),
	}
}

// Stop closes any active listener and invalidates active links on engine shutdown.
func (s *Service) Stop() {
	s.mu.Lock()
	srv := s.httpServer
	stopCh := s.stopJan
	s.httpServer = nil
	s.listener = nil
	s.boundPort = 0
	s.stopJan = nil
	s.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	if srv != nil {
		_ = srv.Close()
	}
}

// CreateLink provisions a new expiring LAN download link or browser dropbox and starts the listener if needed.
func (s *Service) CreateLink(in CreateShareInput) (ShareLink, error) {
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = ModeDownload
	}
	if mode != ModeDownload && mode != ModeReceive {
		return ShareLink{}, fmt.Errorf("unsupported share mode %q", in.Mode)
	}

	ttl := in.TTLMinutes
	if ttl <= 0 {
		ttl = defaultTTLMinute
	}
	if ttl > maxTTLMinutes {
		ttl = maxTTLMinutes
	}
	if in.MaxUses < 0 {
		return ShareLink{}, errors.New("maxUses cannot be negative")
	}

	var files []ShareFileItem
	cleanText := strings.TrimSpace(in.TextContent)
	if mode == ModeDownload {
		var err error
		files, err = collectShareFiles(in.Paths)
		if err != nil {
			return ShareLink{}, err
		}
		if len(files) == 0 && cleanText == "" {
			return ShareLink{}, errors.New("select at least one file or enter text to share")
		}
	}

	token, err := generateCapabilityToken(24)
	if err != nil {
		return ShareLink{}, err
	}

	now := time.Now().UnixMilli()
	title := strings.TrimSpace(in.Title)
	if title == "" {
		switch {
		case mode == ModeReceive:
			title = fmt.Sprintf("Drop files to %s", s.getSettings().DeviceName)
		case len(files) == 1:
			title = files[0].Name
		case len(files) > 1:
			title = fmt.Sprintf("%s + %d more", files[0].Name, len(files)-1)
		default:
			title = "Shared note"
		}
	}

	link := &ShareLink{
		ID:          uuid.NewString(),
		Token:       token,
		Mode:        mode,
		Title:       title,
		Files:       files,
		TextContent: cleanText,
		MaxUses:     in.MaxUses,
		ExpiresAt:   now + int64(ttl)*60_000,
		CreatedAt:   now,
	}

	cleanPIN := strings.TrimSpace(in.PIN)
	if cleanPIN != "" {
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return ShareLink{}, err
		}
		link.HasPIN = true
		link.pinSalt = salt
		link.pinHash = hashPIN(salt, cleanPIN)
	}

	s.mu.Lock()
	port, err := s.ensureListenerLocked()
	if err != nil {
		s.mu.Unlock()
		return ShareLink{}, err
	}
	urls := s.buildURLs(port, token)
	link.AllURLs = urls
	if len(urls) > 0 {
		link.URL = urls[0]
	}
	s.linksByID[link.ID] = link
	s.linksByToken[link.Token] = link
	snapshot := cloneLink(link)
	s.mu.Unlock()

	if s.store != nil {
		_ = s.store.RecordAuditLog("webshare_created", "local", fmt.Sprintf("Created %s LAN link %q (TTL %dm, PIN=%v)", mode, title, ttl, link.HasPIN), "info")
	}
	if s.emit != nil {
		s.emit("webshare:updated", snapshot)
	}
	return snapshot, nil
}

// ListLinks returns all temporary links newest-first, pruning the listener if none remain active.
func (s *Service) ListLinks() []ShareLink {
	now := time.Now().UnixMilli()
	s.mu.Lock()
	out := make([]ShareLink, 0, len(s.linksByID))
	anyActive := false
	for _, l := range s.linksByID {
		if l.IsActive(now) {
			anyActive = true
		}
		out = append(out, cloneLink(l))
	}
	if !anyActive {
		s.stopListenerLocked()
	}
	s.mu.Unlock()

	// Sort newest first.
	slices.SortFunc(out, func(a, b ShareLink) int {
		if a.CreatedAt > b.CreatedAt {
			return -1
		}
		if a.CreatedAt < b.CreatedAt {
			return 1
		}
		return 0
	})
	return out
}

// RevokeLink immediately disables a temporary link and closes the listener if no active links remain.
func (s *Service) RevokeLink(id string) error {
	now := time.Now().UnixMilli()
	s.mu.Lock()
	l, ok := s.linksByID[id]
	if !ok {
		s.mu.Unlock()
		return errors.New("share link not found")
	}
	l.Revoked = true
	snapshot := cloneLink(l)
	anyActive := false
	for _, other := range s.linksByID {
		if other.IsActive(now) {
			anyActive = true
			break
		}
	}
	if !anyActive {
		s.stopListenerLocked()
	}
	s.mu.Unlock()

	if s.store != nil {
		_ = s.store.RecordAuditLog("webshare_revoked", "local", fmt.Sprintf("Revoked LAN link %q", snapshot.Title), "info")
	}
	if s.emit != nil {
		s.emit("webshare:updated", snapshot)
	}
	return nil
}

func (s *Service) ensureListenerLocked() (int, error) {
	if s.httpServer != nil && s.boundPort > 0 {
		return s.boundPort, nil
	}
	addr := ":0"
	if s.bindHost != "" {
		addr = net.JoinHostPort(s.bindHost, "0")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return 0, fmt.Errorf("bind webshare listener: %w", err)
	}
	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /s/{token}", s.handleLanding)
	mux.HandleFunc("POST /s/{token}/auth", s.handleAuthPIN)
	mux.HandleFunc("GET /s/{token}/file/{idx}", s.handleFileDownload)
	mux.HandleFunc("POST /s/{token}/upload", s.handleBrowserUpload)
	mux.HandleFunc("POST /s/{token}/text", s.handleBrowserText)

	srv := &http.Server{
		Handler:           s.withSecurityHeaders(mux),
		ReadHeaderTimeout: 10 * time.Second,
		MaxHeaderBytes:    64 * 1024,
	}
	stopJan := make(chan struct{})

	s.listener = ln
	s.httpServer = srv
	s.boundPort = port
	s.stopJan = stopJan

	go func() { _ = srv.Serve(ln) }()
	go s.runJanitor(stopJan)

	return port, nil
}

func (s *Service) stopListenerLocked() {
	srv := s.httpServer
	stopCh := s.stopJan
	s.httpServer = nil
	s.listener = nil
	s.boundPort = 0
	s.stopJan = nil
	if stopCh != nil {
		close(stopCh)
	}
	if srv != nil {
		go func() { _ = srv.Close() }()
	}
}

func (s *Service) runJanitor(stop <-chan struct{}) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			now := time.Now()
			s.mu.Lock()
			s.pruneStaleLocked(now)
			nowMs := now.UnixMilli()
			anyActive := false
			for _, l := range s.linksByID {
				if l.IsActive(nowMs) {
					anyActive = true
					break
				}
			}
			if !anyActive {
				s.stopListenerLocked()
				s.mu.Unlock()
				return
			}
			s.mu.Unlock()
		}
	}
}

func (s *Service) pruneStaleLocked(now time.Time) {
	attemptCutoff := now.Add(-1 * time.Minute)
	for host, prev := range s.pinAttempts {
		kept := prev[:0]
		for _, ts := range prev {
			if ts.After(attemptCutoff) {
				kept = append(kept, ts)
			}
		}
		if len(kept) == 0 {
			delete(s.pinAttempts, host)
		} else {
			s.pinAttempts[host] = kept
		}
	}

	linkCutoffMs := now.Add(-1 * time.Hour).UnixMilli()
	nowMs := now.UnixMilli()
	for id, l := range s.linksByID {
		if !l.IsActive(nowMs) && (l.ExpiresAt <= linkCutoffMs || (l.Revoked && l.CreatedAt <= linkCutoffMs)) {
			delete(s.linksByID, id)
			delete(s.linksByToken, l.Token)
		}
	}
}

func (s *Service) buildURLs(port int, token string) []string {
	if s.bindHost != "" {
		return []string{fmt.Sprintf("http://%s/s/%s", net.JoinHostPort(s.bindHost, strconv.Itoa(port)), token)}
	}
	eps := discovery.LocalEndpoints(port)
	if len(eps) == 0 {
		return []string{fmt.Sprintf("http://127.0.0.1:%d/s/%s", port, token)}
	}
	out := make([]string, 0, len(eps))
	for _, ep := range eps {
		out = append(out, fmt.Sprintf("http://%s/s/%s", ep, token))
	}
	return out
}

func (s *Service) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (s *Service) lookupActiveLink(token string) (*ShareLink, bool) {
	now := time.Now().UnixMilli()
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.linksByToken[token]
	if !ok || !l.IsActive(now) {
		return nil, false
	}
	return l, true
}

func (s *Service) isPINAuthorized(r *http.Request, l *ShareLink) bool {
	if !l.HasPIN {
		return true
	}
	c, err := r.Cookie("bridge_share_auth")
	if err != nil || c.Value == "" {
		return false
	}
	parts := strings.SplitN(c.Value, ".", 2)
	if len(parts) != 2 {
		return false
	}
	expSec, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().Unix() > expSec {
		return false
	}
	expected := s.signSession(l.Token, expSec)
	return subtle.ConstantTimeCompare([]byte(parts[1]), []byte(expected)) == 1
}

func (s *Service) signSession(token string, expSec int64) string {
	mac := hmac.New(sha256.New, s.cookieSecret[:])
	_, _ = mac.Write([]byte(fmt.Sprintf("bridge-webshare-v1|%s|%d", token, expSec)))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Service) allowPINAttempt(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil || host == "" {
		host = remoteAddr
	}
	now := time.Now()
	cutoff := now.Add(-1 * time.Minute)

	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.pinAttempts[host]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= 5 {
		s.pinAttempts[host] = kept
		return false
	}
	s.pinAttempts[host] = append(kept, now)
	return true
}

func (s *Service) handleLanding(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	l, ok := s.lookupActiveLink(token)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if !ok {
		w.WriteHeader(http.StatusGone)
		_ = pageTemplate.Execute(w, pageViewData{
			Expired:    true,
			DeviceName: s.getSettings().DeviceName,
		})
		return
	}

	authed := s.isPINAuthorized(r, l)
	s.mu.Lock()
	snap := cloneLink(l)
	s.mu.Unlock()

	remMin := int((snap.ExpiresAt - time.Now().UnixMilli() + 59_999) / 60_000)
	if remMin < 1 {
		remMin = 1
	}

	_ = pageTemplate.Execute(w, pageViewData{
		DeviceName:   s.getSettings().DeviceName,
		Link:         snap,
		NeedsPIN:     snap.HasPIN && !authed,
		PINError:     r.URL.Query().Get("err") == "1",
		RemainingMin: remMin,
	})
}

func (s *Service) handleAuthPIN(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	l, ok := s.lookupActiveLink(token)
	if !ok {
		http.Error(w, "link expired or revoked", http.StatusGone)
		return
	}
	if !s.allowPINAttempt(r.RemoteAddr) {
		http.Error(w, "too many PIN attempts; wait 60 seconds", http.StatusTooManyRequests)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	pin := strings.TrimSpace(r.FormValue("pin"))
	got := hashPIN(l.pinSalt, pin)
	if subtle.ConstantTimeCompare(got[:], l.pinHash[:]) != 1 {
		http.Redirect(w, r, "/s/"+url.PathEscape(token)+"?err=1", http.StatusSeeOther)
		return
	}

	expSec := l.ExpiresAt / 1000
	sig := s.signSession(l.Token, expSec)
	http.SetCookie(w, &http.Cookie{
		Name:     "bridge_share_auth",
		Value:    fmt.Sprintf("%d.%s", expSec, sig),
		Path:     "/s/" + token,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	http.Redirect(w, r, "/s/"+url.PathEscape(token), http.StatusSeeOther)
}

func (s *Service) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	idx, err := strconv.Atoi(r.PathValue("idx"))
	if err != nil || idx < 0 {
		http.NotFound(w, r)
		return
	}

	now := time.Now().UnixMilli()
	s.mu.Lock()
	l, ok := s.linksByToken[token]
	if !ok || !l.IsActive(now) || l.Mode != ModeDownload || idx >= len(l.Files) {
		s.mu.Unlock()
		http.Error(w, "link expired or file not found", http.StatusGone)
		return
	}
	if !s.isPINAuthorized(r, l) {
		s.mu.Unlock()
		http.Error(w, "PIN verification required", http.StatusUnauthorized)
		return
	}
	item := l.Files[idx]
	// Count initial downloads (no Range header or Range starting at byte 0) so browser Range resume works smoothly.
	rangeHdr := strings.TrimSpace(r.Header.Get("Range"))
	countThis := rangeHdr == "" || strings.HasPrefix(rangeHdr, "bytes=0-")
	if countThis {
		if l.MaxUses > 0 && l.UsedCount >= l.MaxUses {
			s.mu.Unlock()
			http.Error(w, "download limit reached", http.StatusGone)
			return
		}
		l.UsedCount++
	}
	snap := cloneLink(l)
	s.mu.Unlock()

	info, err := os.Lstat(item.localPath)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	f, err := os.Open(item.localPath)
	if err != nil {
		http.Error(w, "open failed", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Content-Type", item.MimeType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(item.Name)))
	http.ServeContent(w, r, item.Name, info.ModTime(), f)

	if countThis && s.emit != nil {
		s.emit("webshare:updated", snap)
	}
}

func (s *Service) handleBrowserUpload(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	now := time.Now().UnixMilli()

	s.mu.Lock()
	l, ok := s.linksByToken[token]
	if !ok || !l.IsActive(now) || l.Mode != ModeReceive {
		s.mu.Unlock()
		writeJSON(w, http.StatusGone, map[string]any{"error": "receiver link expired or revoked"})
		return
	}
	if !s.isPINAuthorized(r, l) {
		s.mu.Unlock()
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "PIN verification required"})
		return
	}
	if l.MaxUses > 0 && l.UsedCount >= l.MaxUses {
		s.mu.Unlock()
		writeJSON(w, http.StatusGone, map[string]any{"error": "upload limit reached"})
		return
	}
	l.UsedCount++
	snap := cloneLink(l)
	s.mu.Unlock()

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "expected multipart/form-data"})
		return
	}

	cfg := s.getSettings()
	destRoot := cfg.DownloadDir
	if strings.HasPrefix(destRoot, "~/") {
		if home, hErr := os.UserHomeDir(); hErr == nil {
			destRoot = filepath.Join(home, destRoot[2:])
		}
	}
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "prepare download folder failed"})
		return
	}

	var savedNames []string
	for {
		part, pErr := mr.NextPart()
		if errors.Is(pErr, io.EOF) {
			break
		}
		if pErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "upload stream interrupted"})
			return
		}
		rawName := filepath.Base(strings.TrimSpace(part.FileName()))
		if rawName == "" || rawName == "." || rawName == "/" {
			_ = part.Close()
			continue
		}
		cleanRel, sErr := transfer.SanitizeRelativePath(rawName)
		if sErr != nil {
			_ = part.Close()
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unsafe filename rejected"})
			return
		}

		stagePath := filepath.Join(destRoot, fmt.Sprintf(".webdrop-%s.bridgepart", uuid.NewString()))
		outFile, fErr := os.OpenFile(stagePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if fErr != nil {
			_ = part.Close()
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "create staging file failed"})
			return
		}
		hasher := sha256.New()
		written, cErr := io.Copy(io.MultiWriter(outFile, hasher), part)
		_ = outFile.Close()
		_ = part.Close()
		if cErr != nil {
			_ = os.Remove(stagePath)
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "failed reading uploaded file"})
			return
		}
		shaHex := hex.EncodeToString(hasher.Sum(nil))

		targetPath, rErr := transfer.ResolveSafeDestination(destRoot, cleanRel)
		if rErr != nil {
			_ = os.Remove(stagePath)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "resolve destination failed"})
			return
		}
		res, pErr := transfer.PromoteStagedFile(stagePath, targetPath, shaHex, cfg.ConflictPolicy)
		if pErr != nil {
			_ = os.Remove(stagePath)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "commit file failed"})
			return
		}
		if res.Status == "skipped" {
			_ = os.Remove(stagePath)
			savedNames = append(savedNames, filepath.Base(res.FinalPath)+" (skipped duplicate)")
			continue
		}
		finalName := filepath.Base(res.FinalPath)
		savedNames = append(savedNames, finalName)

		s.recordBrowserFileInInbox(finalName, res.FinalPath, shaHex, written, r.RemoteAddr)
	}

	if len(savedNames) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "no files uploaded"})
		return
	}
	if s.store != nil {
		_ = s.store.RecordAuditLog("webshare_upload_received", r.RemoteAddr, fmt.Sprintf("Received %d file(s) via Browser Receiver: %s", len(savedNames), strings.Join(savedNames, ", ")), "info")
	}
	if s.emit != nil {
		s.emit("webshare:updated", snap)
		s.emit("webshare:received", map[string]any{
			"title": fmt.Sprintf("Received %d file(s) via Browser Drop", len(savedNames)),
			"files": savedNames,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": savedNames})
}

func (s *Service) handleBrowserText(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	now := time.Now().UnixMilli()

	s.mu.Lock()
	l, ok := s.linksByToken[token]
	if !ok || !l.IsActive(now) || l.Mode != ModeReceive {
		s.mu.Unlock()
		writeJSON(w, http.StatusGone, map[string]any{"error": "receiver link expired or revoked"})
		return
	}
	if !s.isPINAuthorized(r, l) {
		s.mu.Unlock()
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "PIN verification required"})
		return
	}
	if l.MaxUses > 0 && l.UsedCount >= l.MaxUses {
		s.mu.Unlock()
		writeJSON(w, http.StatusGone, map[string]any{"error": "upload limit reached"})
		return
	}
	l.UsedCount++
	snap := cloneLink(l)
	s.mu.Unlock()

	var payload struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	clean := intel.SanitizeIndexText(payload.Text)
	if clean == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "text cannot be empty"})
		return
	}

	if s.inboxSvc != nil {
		firstLine := strings.SplitN(clean, "\n", 2)[0]
		if len(firstLine) > 64 {
			firstLine = firstLine[:64]
		}
		it, err := s.inboxSvc.CreateNote(firstLine, clean, []string{"browser-drop"}, "browser-drop", "Browser Drop")
		if err == nil && s.emit != nil {
			s.emit("inbox:updated", it)
		}
	}
	if s.store != nil {
		_ = s.store.RecordAuditLog("webshare_text_received", r.RemoteAddr, "Received text note via Browser Receiver", "info")
	}
	if s.emit != nil {
		s.emit("webshare:updated", snap)
		s.emit("webshare:received", map[string]any{"title": "Received note via Browser Drop"})
	}
	writeJSON(w, http.StatusOK, map[string]any{"received": true})
}

func (s *Service) recordBrowserFileInInbox(name, finalPath, shaHex string, sizeBytes int64, remoteAddr string) {
	if s.inboxSvc == nil {
		return
	}
	mimeType := detectMimeType(name)
	tr := &storage.TransferRecord{
		ID:           "webdrop-" + uuid.NewString(),
		Direction:    "receive",
		Kind:         "file",
		PeerDeviceID: "browser-drop",
		PeerName:     "Browser Drop",
		PeerAddr:     remoteAddr,
		Status:       storage.StatusCompleted,
		Items: []storage.TransferItem{{
			ItemIndex:    0,
			RelPath:      name,
			SizeBytes:    sizeBytes,
			SHA256Actual: shaHex,
			FinalPath:    finalPath,
			MimeType:     mimeType,
			Status:       "completed",
		}},
	}
	if added, err := s.inboxSvc.IngestTransfer(tr, map[int]string{0: mimeType}); err == nil {
		for _, it := range added {
			tags := append([]string{}, it.Tags...)
			hasTag := false
			for _, t := range tags {
				if t == "browser-drop" {
					hasTag = true
					break
				}
			}
			if !hasTag {
				tags = append(tags, "browser-drop")
				_ = s.inboxSvc.UpdateTags(it.ID, tags)
				it.Tags = tags
			}
			if s.emit != nil {
				s.emit("inbox:updated", it)
			}
		}
	}
}

func collectShareFiles(paths []string) ([]ShareFileItem, error) {
	var out []ShareFileItem
	for _, raw := range paths {
		clean := filepath.Clean(strings.TrimSpace(raw))
		if clean == "" || clean == "." {
			continue
		}
		info, err := os.Lstat(clean)
		if err != nil {
			return nil, fmt.Errorf("stat %q: %w", clean, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("symlinks cannot be shared (%q)", clean)
		}
		if info.IsDir() {
			err := filepath.WalkDir(clean, func(p string, d os.DirEntry, wErr error) error {
				if wErr != nil {
					return wErr
				}
				if d.Type()&os.ModeSymlink != 0 {
					if d.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if d.IsDir() {
					return nil
				}
				if len(out) >= maxSharedFiles {
					return fmt.Errorf("too many files in share link (max %d)", maxSharedFiles)
				}
				fi, err := d.Info()
				if err != nil || !fi.Mode().IsRegular() {
					return nil
				}
				item, err := buildShareFileItem(len(out), p, fi.Size())
				if err != nil {
					return err
				}
				out = append(out, item)
				return nil
			})
			if err != nil {
				return nil, err
			}
		} else if info.Mode().IsRegular() {
			if len(out) >= maxSharedFiles {
				return nil, fmt.Errorf("too many files in share link (max %d)", maxSharedFiles)
			}
			item, err := buildShareFileItem(len(out), clean, info.Size())
			if err != nil {
				return nil, err
			}
			out = append(out, item)
		}
	}
	return out, nil
}

func buildShareFileItem(index int, path string, size int64) (ShareFileItem, error) {
	sha, err := transfer.FileSHA256(path)
	if err != nil {
		return ShareFileItem{}, err
	}
	name := filepath.Base(path)
	return ShareFileItem{
		Index:     index,
		Name:      name,
		SizeBytes: size,
		SHA256:    sha,
		MimeType:  detectMimeType(name),
		localPath: path,
	}, nil
}

func detectMimeType(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if ext != "" {
		if m := mime.TypeByExtension(ext); m != "" {
			return m
		}
	}
	return "application/octet-stream"
}

func generateCapabilityToken(byteLen int) (string, error) {
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashPIN(salt []byte, pin string) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte("bridge-webshare-pin-v1|"))
	_, _ = h.Write(salt)
	_, _ = h.Write([]byte("|"))
	_, _ = h.Write([]byte(pin))
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func cloneLink(l *ShareLink) ShareLink {
	cp := *l
	cp.pinSalt = nil
	cp.AllURLs = append([]string(nil), l.AllURLs...)
	cp.Files = make([]ShareFileItem, len(l.Files))
	for i, f := range l.Files {
		cp.Files[i] = ShareFileItem{
			Index:     f.Index,
			Name:      f.Name,
			SizeBytes: f.SizeBytes,
			SHA256:    f.SHA256,
			MimeType:  f.MimeType,
		}
	}
	return cp
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type pageViewData struct {
	Expired      bool
	DeviceName   string
	Link         ShareLink
	NeedsPIN     bool
	PINError     bool
	RemainingMin int
}

var pageTemplate = template.Must(template.New("webshare").Funcs(template.FuncMap{
	"humanBytes": func(b int64) string {
		if b < 1024 {
			return fmt.Sprintf("%d B", b)
		}
		units := []string{"KB", "MB", "GB", "TB"}
		v := float64(b)
		idx := -1
		for v >= 1024 && idx < len(units)-1 {
			v /= 1024
			idx++
		}
		return fmt.Sprintf("%.1f %s", v, units[idx])
	},
	"shortSha": func(s string) string {
		if len(s) <= 12 {
			return s
		}
		return s[:12]
	},
}).Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>bridge · {{if .Expired}}Link Expired{{else}}{{.Link.Title}}{{end}}</title>
<style>
  :root {
    color-scheme: dark light;
    --bg: #090909;
    --surface: #151515;
    --elevated: #1C1C1C;
    --border: #292929;
    --border-strong: #3E3E3E;
    --text: #F5F5F5;
    --muted: #9A9A9A;
    --ok: #2E9E6B;
    --warn: #D4943A;
    --err: #D65A5A;
    --shadow: 0 18px 50px rgba(0, 0, 0, 0.45);
    --accent-bg: #F5F5F5;
    --accent-fg: #090909;
  }
  @media (prefers-color-scheme: light) {
    :root {
      --bg: #F6F7F9;
      --surface: #FFFFFF;
      --elevated: #F1F3F5;
      --border: #E4E7EC;
      --border-strong: #C9CFD8;
      --text: #111418;
      --muted: #5C6470;
      --ok: #1C7D52;
      --warn: #B07219;
      --err: #C03939;
      --shadow: 0 16px 42px rgba(17, 20, 24, 0.08);
      --accent-bg: #111418;
      --accent-fg: #FFFFFF;
    }
  }
  * { box-sizing: border-box; }
  body {
    margin: 0;
    min-height: 100dvh;
    background: var(--bg);
    color: var(--text);
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Inter, Roboto, sans-serif;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 20px;
    -webkit-font-smoothing: antialiased;
  }
  main {
    width: 100%;
    max-width: 520px;
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 14px;
    padding: 24px;
    box-shadow: var(--shadow);
  }
  .brand {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 18px;
    padding-bottom: 14px;
    border-bottom: 1px solid var(--border);
  }
  .brand-left {
    display: inline-flex;
    align-items: center;
    gap: 8px;
  }
  .brand-mark {
    width: 24px;
    height: 24px;
    border-radius: 6px;
    background: var(--accent-bg);
    color: var(--accent-fg);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
  }
  .brand-name { font-size: 16px; font-weight: 600; letter-spacing: -0.025em; }
  .badge {
    font-size: 11px;
    color: var(--muted);
    background: var(--elevated);
    border: 1px solid var(--border);
    border-radius: 999px;
    padding: 3px 9px;
    font-variant-numeric: tabular-nums;
  }
  h1 { font-size: 19px; font-weight: 600; letter-spacing: -0.015em; margin: 0 0 6px; word-break: break-word; }
  p.sub { font-size: 13px; color: var(--muted); margin: 0 0 18px; line-height: 1.45; }
  .item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    background: var(--elevated);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 12px 14px;
    margin-bottom: 8px;
  }
  .item-meta { min-width: 0; }
  .item-name { font-size: 13px; font-weight: 500; word-break: break-word; }
  .item-sub { font-size: 11px; color: var(--muted); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; margin-top: 3px; }
  .btn, button {
    appearance: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    background: var(--accent-bg);
    color: var(--accent-fg);
    border: 1px solid var(--accent-bg);
    border-radius: 8px;
    padding: 9px 15px;
    font-size: 12.5px;
    font-weight: 600;
    text-decoration: none;
    cursor: pointer;
    white-space: nowrap;
    transition: opacity 0.15s ease, border-color 0.15s ease, background 0.15s ease;
  }
  .btn:hover, button:hover:not(:disabled) { opacity: 0.9; }
  button:disabled { opacity: 0.55; cursor: not-allowed; }
  .btn-ghost {
    background: transparent;
    color: var(--text);
    border: 1px solid var(--border);
  }
  .btn-ghost:hover:not(:disabled) {
    background: var(--elevated);
    border-color: var(--border-strong);
    opacity: 1;
  }
  .dropzone {
    position: relative;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    text-align: center;
    gap: 6px;
    padding: 22px 16px;
    border: 1.5px dashed var(--border-strong);
    border-radius: 10px;
    background: var(--elevated);
    cursor: pointer;
    margin-bottom: 12px;
    transition: border-color 0.15s ease, background 0.15s ease, transform 0.15s ease;
  }
  .dropzone:hover, .dropzone:focus-within {
    border-color: var(--text);
  }
  .dropzone.over {
    border-color: var(--ok);
    background: color-mix(in srgb, var(--ok) 10%, var(--elevated));
    transform: scale(1.005);
  }
  .dropzone-icon {
    color: var(--muted);
    margin-bottom: 2px;
  }
  .dropzone-title {
    font-size: 13px;
    font-weight: 600;
    color: var(--text);
  }
  .dropzone-sub {
    font-size: 11.5px;
    color: var(--muted);
  }
  .dropzone-files {
    margin-top: 6px;
    font-size: 11.5px;
    color: var(--text);
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
    word-break: break-word;
    max-width: 100%;
  }
  .sr-file {
    position: absolute;
    width: 1px;
    height: 1px;
    opacity: 0;
    overflow: hidden;
    pointer-events: none;
  }
  input[type="password"], textarea {
    width: 100%;
    background: var(--bg);
    color: var(--text);
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 10px 12px;
    font-size: 13px;
    margin-bottom: 10px;
    transition: border-color 0.15s ease;
  }
  input[type="password"]:focus, textarea:focus {
    outline: none;
    border-color: var(--border-strong);
  }
  input:not([type="range"]):user-invalid { border-color: var(--err); }
  textarea { resize: vertical; min-height: 88px; font-family: inherit; line-height: 1.45; }
  pre.note {
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 12px;
    font-size: 12px;
    white-space: pre-wrap;
    word-break: break-word;
    max-height: 260px;
    overflow: auto;
    margin: 0 0 10px;
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  }
  progress {
    appearance: none;
    border: 0 solid;
    overflow: clip;
    width: 100%;
    height: 6px;
    border-radius: 999px;
    background: var(--elevated);
    margin-top: 10px;
  }
  progress::-webkit-progress-bar { background: transparent; }
  progress::-webkit-progress-value { background: var(--ok); border-radius: 999px; transition: inline-size 0.2s; }
  progress::-moz-progress-bar { background: var(--ok); border-radius: 999px; transition: inline-size 0.2s; }
  .status { font-size: 12px; margin-top: 10px; color: var(--ok); min-height: 18px; }
  .err { color: var(--err); font-size: 12px; margin-bottom: 10px; }
  .foot {
    margin-top: 20px;
    padding-top: 14px;
    border-top: 1px solid var(--border);
    font-size: 11px;
    color: var(--muted);
    text-align: center;
  }
  .foot a {
    color: var(--text);
    text-decoration: none;
    font-weight: 500;
  }
  .foot a:hover { text-decoration: underline; }
</style>
</head>
<body>
<main>
  <div class="brand">
    <span class="brand-left">
      <span class="brand-mark" aria-hidden="true">
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
          <path d="M5 17C7.5 11 11.5 11 14 17"/>
          <path d="M10 7C12.5 13 16.5 13 19 7"/>
        </svg>
      </span>
      <span class="brand-name">bridge</span>
    </span>
    {{if not .Expired}}<span class="badge">Expires in {{.RemainingMin}}m</span>{{end}}
  </div>

  {{if .Expired}}
    <h1>Link expired or revoked</h1>
    <p class="sub">This temporary local-network link from {{.DeviceName}} is no longer active.</p>
  {{else if .NeedsPIN}}
    <h1>PIN required</h1>
    <p class="sub">Enter the PIN shown on {{.DeviceName}} to access "{{.Link.Title}}".</p>
    {{if .PINError}}<div class="err" role="alert">Incorrect PIN. Please try again.</div>{{end}}
    <form method="post" action="/s/{{.Link.Token}}/auth">
      <label for="pin" style="display:block;font-size:12px;color:var(--muted);margin-bottom:6px">Access PIN</label>
      <input id="pin" name="pin" type="password" inputmode="text" autocomplete="off" required autofocus placeholder="Enter PIN">
      <button type="submit" style="width:100%">Unlock</button>
    </form>
  {{else if eq .Link.Mode "download"}}
    <h1>{{.Link.Title}}</h1>
    <p class="sub">Shared directly from {{.DeviceName}} over your local network.</p>

    {{if .Link.TextContent}}
      <pre class="note" id="shared-note">{{.Link.TextContent}}</pre>
      <button type="button" class="btn-ghost" id="copy-btn" style="margin-bottom:14px">Copy Text</button>
    {{end}}

    {{range .Link.Files}}
      <div class="item">
        <div class="item-meta">
          <div class="item-name">{{.Name}}</div>
          <div class="item-sub">{{humanBytes .SizeBytes}} · SHA-256 {{shortSha .SHA256}}…</div>
        </div>
        <a class="btn" href="/s/{{$.Link.Token}}/file/{{.Index}}">Download</a>
      </div>
    {{end}}
  {{else}}
    <h1>{{.Link.Title}}</h1>
    <p class="sub">Send files or a note straight to {{.DeviceName}}'s Bridge Inbox—no app required.</p>

    <form id="upload-form">
      <label class="dropzone" id="dropzone" for="file-input">
        <svg class="dropzone-icon" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/>
          <polyline points="17 8 12 3 7 8"/>
          <line x1="12" y1="3" x2="12" y2="15"/>
        </svg>
        <span class="dropzone-title">Drop files here or click to browse</span>
        <span class="dropzone-sub">Transfers stay on your local Wi-Fi</span>
        <span class="dropzone-files" id="dropzone-files" hidden></span>
        <input id="file-input" class="sr-file" type="file" name="files" multiple>
      </label>
      <button type="submit" id="upload-btn" style="width:100%">Send Files to {{.DeviceName}}</button>
      <progress id="upload-progress" value="0" max="100" aria-label="Upload progress" hidden></progress>
    </form>

    <hr style="border:0;border-top:1px solid var(--border);margin:18px 0">

    <form id="text-form">
      <label for="note-input" style="display:block;font-size:12px;color:var(--muted);margin-bottom:6px">Or send text / link</label>
      <textarea id="note-input" placeholder="Paste a link or note..."></textarea>
      <button type="submit" class="btn-ghost" style="width:100%">Send Note</button>
    </form>

    <div id="live-status" class="status" role="status" aria-live="polite"></div>
  {{end}}

  <div class="foot">Powered by <a href="https://mohi1038.github.io/bridge/" target="_blank" rel="noopener noreferrer">Bridge</a> · Local LAN transfer · Zero cloud</div>
</main>
<script>
(() => {
  const fmtBytes = (n) => {
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    let v = Number(n || 0);
    let i = 0;
    while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
    return (i === 0 ? Math.round(v) : v.toFixed(1)) + ' ' + units[i];
  };
  const copyBtn = document.getElementById('copy-btn');
  if (copyBtn) {
    copyBtn.addEventListener('click', async () => {
      const txt = document.getElementById('shared-note')?.textContent || '';
      try {
        await navigator.clipboard.writeText(txt);
        copyBtn.textContent = 'Copied';
      } catch {}
    });
  }
  const statusEl = document.getElementById('live-status');
  const setStatus = (msg, isErr) => {
    if (!statusEl) return;
    statusEl.textContent = msg;
    statusEl.style.color = isErr ? 'var(--err)' : 'var(--ok)';
  };
  const dropzone = document.getElementById('dropzone');
  const dropFiles = document.getElementById('dropzone-files');
  const fileInput = document.getElementById('file-input');
  const renderSelected = (files) => {
    if (!dropFiles) return;
    if (!files || files.length === 0) {
      dropFiles.hidden = true;
      dropFiles.textContent = '';
      return;
    }
    let total = 0;
    const names = [];
    for (const f of files) {
      total += f.size || 0;
      names.push(f.name);
    }
    const preview = names.length <= 3 ? names.join(', ') : names.slice(0, 3).join(', ') + ' +' + (names.length - 3) + ' more';
    dropFiles.textContent = files.length + ' selected (' + fmtBytes(total) + '): ' + preview;
    dropFiles.hidden = false;
  };
  if (fileInput) {
    fileInput.addEventListener('change', () => renderSelected(fileInput.files));
  }
  if (dropzone && fileInput) {
    const prevent = (e) => { e.preventDefault(); e.stopPropagation(); };
    ['dragenter', 'dragover'].forEach((ev) => {
      dropzone.addEventListener(ev, (e) => {
        prevent(e);
        dropzone.classList.add('over');
      });
    });
    ['dragleave', 'drop'].forEach((ev) => {
      dropzone.addEventListener(ev, (e) => {
        prevent(e);
        dropzone.classList.remove('over');
      });
    });
    dropzone.addEventListener('drop', (e) => {
      const dropped = e.dataTransfer?.files;
      if (!dropped || dropped.length === 0) return;
      try {
        const dt = new DataTransfer();
        for (const f of dropped) dt.items.add(f);
        fileInput.files = dt.files;
      } catch {
        // Fallback if DataTransfer constructor is restricted.
      }
      renderSelected(fileInput.files);
    });
  }
  const upForm = document.getElementById('upload-form');
  if (upForm) {
    upForm.addEventListener('submit', (e) => {
      e.preventDefault();
      const input = document.getElementById('file-input');
      const prog = document.getElementById('upload-progress');
      const btn = document.getElementById('upload-btn');
      if (!input.files || input.files.length === 0) {
        setStatus('Select at least one file first.', true);
        return;
      }
      const fd = new FormData();
      let totalSelected = 0;
      for (const f of input.files) {
        fd.append('files', f, f.name);
        totalSelected += f.size || 0;
      }
      prog.hidden = false;
      prog.value = 0;
      btn.disabled = true;
      setStatus('Sending 0% · 0 B / ' + fmtBytes(totalSelected), false);

      const xhr = new XMLHttpRequest();
      xhr.open('POST', '/s/{{.Link.Token}}/upload');
      xhr.upload.onprogress = (ev) => {
        if (ev.lengthComputable && ev.total > 0) {
          const pct = Math.round((ev.loaded / ev.total) * 100);
          prog.value = pct;
          setStatus('Sending ' + pct + '% · ' + fmtBytes(ev.loaded) + ' / ' + fmtBytes(ev.total), false);
        }
      };
      xhr.onload = () => {
        btn.disabled = false;
        prog.hidden = true;
        try {
          const res = JSON.parse(xhr.responseText || '{}');
          if (xhr.status >= 200 && xhr.status < 300) {
            input.value = '';
            renderSelected(null);
            setStatus('Sent: ' + (res.saved || []).join(', '), false);
          } else {
            setStatus(res.error || 'Upload failed', true);
          }
        } catch {
          setStatus('Upload failed', true);
        }
      };
      xhr.onerror = () => {
        btn.disabled = false;
        prog.hidden = true;
        setStatus('Network connection interrupted.', true);
      };
      xhr.send(fd);
    });
  }
  const txtForm = document.getElementById('text-form');
  if (txtForm) {
    txtForm.addEventListener('submit', async (e) => {
      e.preventDefault();
      const area = document.getElementById('note-input');
      const text = (area.value || '').trim();
      if (!text) {
        setStatus('Enter text or a link first.', true);
        return;
      }
      const r = await fetch('/s/{{.Link.Token}}/text', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({text})
      });
      const res = await r.json().catch(() => ({}));
      if (r.ok) {
        area.value = '';
        setStatus('Note delivered to Inbox.', false);
      } else {
        setStatus(res.error || 'Failed to send note', true);
      }
    });
  }
})();
</script>
</body>
</html>`))
