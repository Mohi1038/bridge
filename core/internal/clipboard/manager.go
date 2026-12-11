package clipboard

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/bridge-connect/bridge/core/internal/storage"
	"github.com/google/uuid"
)

var (
	reAPIKey    = regexp.MustCompile(`(?i)\b(sk-[a-zA-Z0-9_-]{16,}|ghp_[a-zA-Z0-9]{20,}|github_pat_[a-zA-Z0-9_]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{20,}|xox[baprs]-[0-9a-zA-Z-]{10,})\b`)
	reJWT       = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`)
	rePEM       = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)
	reOTP       = regexp.MustCompile(`(?i)(otp|verification code|one-time|2fa|auth code|passcode)[^\n]{0,30}\b\d{4,8}\b|\b\d{4,8}\b[^\n]{0,30}(otp|verification code|one-time|2fa|passcode)`)
	reDigits16  = regexp.MustCompile(`\b(?:\d[ -]*?){13,19}\b`)
	defaultExcludedApps = []string{"1password", "bitwarden", "keepassxc", "keychain access", "lastpass", "dashlane", "proton pass"}
)

// SensitivityResult explains why content was blocked from automatic sync.
type SensitivityResult struct {
	Blocked bool   `json:"blocked"`
	Reason  string `json:"reason,omitempty"`
}

// Manager implements opt-in clipboard sync with loop prevention and sensitive-content protection.
type Manager struct {
	mu           sync.Mutex
	store        *storage.Store
	recentRemote []string // ring buffer of up to 16 SHA-256 hashes from remote peers
	paused       bool
}

// NewManager creates a clipboard manager.
func NewManager(store *storage.Store) *Manager {
	return &Manager{store: store}
}

// SetPaused pauses or resumes automatic clipboard sync without forgetting opt-in settings.
func (m *Manager) SetPaused(paused bool) {
	m.mu.Lock()
	m.paused = paused
	m.mu.Unlock()
}

// IsPaused reports whether automatic clipboard sync is temporarily paused.
func (m *Manager) IsPaused() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.paused
}

// HashContent computes the SHA-256 hex digest of clipboard text.
func HashContent(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// ClassifyContent categorizes clipboard text as "url", "code", or "text".
func ClassifyContent(text string) string {
	trimmed := strings.TrimSpace(text)
	if !strings.ContainsAny(trimmed, " \n\t") && (strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "http://")) {
		if u, err := url.ParseRequestURI(trimmed); err == nil && u.Host != "" {
			return "url"
		}
	}
	if strings.Contains(trimmed, "\n") && (strings.Contains(trimmed, "{") || strings.Contains(trimmed, "func ") || strings.Contains(trimmed, "const ") || strings.Contains(trimmed, "import ")) {
		return "code"
	}
	return "text"
}

// CheckSensitivity guards against accidentally leaking secrets, OTPs, private keys, or password-manager entries.
func CheckSensitivity(text, sourceApp string, customExcluded []string) SensitivityResult {
	appLower := strings.ToLower(strings.TrimSpace(sourceApp))
	if appLower != "" {
		for _, ex := range append(defaultExcludedApps, customExcluded...) {
			if ex != "" && strings.Contains(appLower, strings.ToLower(ex)) {
				return SensitivityResult{Blocked: true, Reason: "excluded sensitive application: " + sourceApp}
			}
		}
	}

	if rePEM.MatchString(text) {
		return SensitivityResult{Blocked: true, Reason: "private key material detected"}
	}
	if reAPIKey.MatchString(text) {
		return SensitivityResult{Blocked: true, Reason: "API token or secret key detected"}
	}
	if reJWT.MatchString(text) {
		return SensitivityResult{Blocked: true, Reason: "JWT bearer token detected"}
	}
	if reOTP.MatchString(text) {
		return SensitivityResult{Blocked: true, Reason: "one-time verification code detected"}
	}
	if match := reDigits16.FindString(text); match != "" && passesLuhn(match) {
		return SensitivityResult{Blocked: true, Reason: "payment card number detected"}
	}
	return SensitivityResult{Blocked: false}
}

// RecordRemoteAndStore records an incoming clipboard item from a trusted peer and prevents sync loops.
func (m *Manager) RecordRemoteAndStore(peerID, peerName, content string) (storage.ClipboardEntry, error) {
	hash := HashContent(content)
	m.mu.Lock()
	m.pushHashLocked(hash)
	m.mu.Unlock()

	entry := storage.ClipboardEntry{
		ID:           uuid.NewString(),
		PeerDeviceID: peerID,
		PeerName:     peerName,
		Direction:    "received",
		ContentType:  ClassifyContent(content),
		Content:      content,
		SHA256:       hash,
		CreatedAt:    time.Now().UnixMilli(),
	}
	if err := m.store.AddClipboardEntry(entry); err != nil {
		return entry, err
	}
	return entry, nil
}

// ShouldBroadcastLocal checks opt-in status, pause flag, loop-prevention hash buffer, and sensitivity guards.
func (m *Manager) ShouldBroadcastLocal(content, sourceApp string, cfg storage.Settings) (bool, string) {
	if !cfg.ClipboardSync {
		return false, "clipboard sync disabled (opt-in required)"
	}
	if m.IsPaused() {
		return false, "clipboard sync paused"
	}
	if strings.TrimSpace(content) == "" || len(content) > 512*1024 {
		return false, "empty or oversized clipboard payload"
	}
	hash := HashContent(content)
	m.mu.Lock()
	for _, h := range m.recentRemote {
		if h == hash {
			m.mu.Unlock()
			return false, "loop prevention: matches recently received payload"
		}
	}
	m.mu.Unlock()

	sens := CheckSensitivity(content, sourceApp, cfg.ExcludedClipboardApps)
	if sens.Blocked {
		return false, sens.Reason
	}
	return true, ""
}

// RecordLocalSent saves a manually or automatically sent clipboard item in local history.
func (m *Manager) RecordLocalSent(peerID, peerName, content string) (storage.ClipboardEntry, error) {
	hash := HashContent(content)
	m.mu.Lock()
	m.pushHashLocked(hash)
	m.mu.Unlock()

	entry := storage.ClipboardEntry{
		ID:           uuid.NewString(),
		PeerDeviceID: peerID,
		PeerName:     peerName,
		Direction:    "sent",
		ContentType:  ClassifyContent(content),
		Content:      content,
		SHA256:       hash,
		CreatedAt:    time.Now().UnixMilli(),
	}
	if err := m.store.AddClipboardEntry(entry); err != nil {
		return entry, err
	}
	return entry, nil
}

func (m *Manager) pushHashLocked(h string) {
	m.recentRemote = append(m.recentRemote, h)
	if len(m.recentRemote) > 16 {
		m.recentRemote = m.recentRemote[len(m.recentRemote)-16:]
	}
}

func passesLuhn(raw string) bool {
	var digits []int
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			digits = append(digits, int(r-'0'))
		}
	}
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	sum := 0
	alt := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := digits[i]
		if alt {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		alt = !alt
	}
	return sum%10 == 0
}
