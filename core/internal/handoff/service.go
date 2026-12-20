package handoff

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/bridge-connect/bridge/core/internal/inbox"
	"github.com/bridge-connect/bridge/core/internal/storage"
	"github.com/bridge-connect/bridge/core/internal/transfer"
	"github.com/google/uuid"
)

// Service manages structured cross-device Handoff packages with strict URL scheme validation.
type Service struct {
	store *storage.Store
	inbox *inbox.Service
}

// NewService constructs a Handoff service.
func NewService(store *storage.Store, inboxSvc *inbox.Service) *Service {
	return &Service{store: store, inbox: inboxSvc}
}

// ValidateHTTPURL ensures optional URLs only use http or https schemes with a host.
func ValidateHTTPURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("disallowed URL scheme %q (only http and https are permitted)", u.Scheme)
	}
	if u.Host == "" {
		return "", errors.New("URL must include a host")
	}
	return trimmed, nil
}

// PrepareOutbound validates and persists a locally initiated HandoffPackage before network transmission.
func (s *Service) PrepareOutbound(
	srcDeviceID, srcDeviceName, dstDeviceID string,
	contentType, title, rawURL, selectedText, note, fileRef string,
	tags []string,
) (storage.HandoffPackage, error) {
	safeURL, err := ValidateHTTPURL(rawURL)
	if err != nil {
		return storage.HandoffPackage{}, err
	}
	cleanTitle := strings.TrimSpace(title)
	cleanSel := strings.TrimSpace(selectedText)
	cleanNote := strings.TrimSpace(note)
	cleanFile := strings.TrimSpace(fileRef)
	if safeURL == "" && cleanTitle == "" && cleanSel == "" && cleanNote == "" && cleanFile == "" {
		return storage.HandoffPackage{}, errors.New("handoff package cannot be empty")
	}
	ct := strings.TrimSpace(contentType)
	if ct == "" {
		switch {
		case safeURL != "":
			ct = "url"
		case cleanFile != "":
			ct = "document"
		default:
			ct = "context"
		}
	}
	if cleanTitle == "" {
		switch {
		case safeURL != "":
			cleanTitle = safeURL
		case cleanFile != "":
			cleanTitle = cleanFile
		default:
			cleanTitle = deriveHandoffTitle(cleanSel + "\n" + cleanNote)
		}
	}
	now := time.Now().UnixMilli()
	pkg := storage.HandoffPackage{
		ID:                  uuid.NewString(),
		Direction:           "send",
		ContentType:         ct,
		SourceDeviceID:      srcDeviceID,
		SourceDeviceName:    srcDeviceName,
		DestinationDeviceID: dstDeviceID,
		Title:               cleanTitle,
		URL:                 safeURL,
		SelectedText:        cleanSel,
		Note:                cleanNote,
		FileRef:             cleanFile,
		Tags:                inbox.NormalizeTags(tags),
		Status:              "active",
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if err := s.store.UpsertHandoff(pkg); err != nil {
		return storage.HandoffPackage{}, err
	}
	return pkg, nil
}

// AcceptIncoming validates and persists a peer-sent HandoffPackage on the receiving device.
func (s *Service) AcceptIncoming(pkg storage.HandoffPackage) (storage.HandoffPackage, error) {
	safeURL, err := ValidateHTTPURL(pkg.URL)
	if err != nil {
		return storage.HandoffPackage{}, err
	}
	safeFileRef := ""
	if strings.TrimSpace(pkg.FileRef) != "" {
		cleanRel, fErr := transfer.SanitizeRelativePath(strings.TrimSpace(pkg.FileRef))
		if fErr != nil {
			return storage.HandoffPackage{}, fmt.Errorf("unsafe fileRef: %w", fErr)
		}
		safeFileRef = filepath.ToSlash(cleanRel)
	}
	if strings.TrimSpace(pkg.ID) == "" {
		pkg.ID = uuid.NewString()
	}
	if pkg.ContentType == "" {
		pkg.ContentType = "context"
	}
	if strings.TrimSpace(pkg.Title) == "" {
		pkg.Title = deriveHandoffTitle(safeURL + "\n" + pkg.SelectedText + "\n" + pkg.Note)
	}
	now := time.Now().UnixMilli()
	pkg.Direction = "receive"
	pkg.URL = safeURL
	pkg.FileRef = safeFileRef
	pkg.Status = "active"
	pkg.Tags = inbox.NormalizeTags(pkg.Tags)
	if pkg.CreatedAt <= 0 {
		pkg.CreatedAt = now
	}
	pkg.UpdatedAt = now
	if err := s.store.UpsertHandoff(pkg); err != nil {
		return storage.HandoffPackage{}, err
	}
	_ = s.store.RecordAuditLog("handoff_received", pkg.SourceDeviceID, "Received handoff \""+pkg.Title+"\" from "+pkg.SourceDeviceName, "info")
	return pkg, nil
}

// List returns non-dismissed handoffs newest-first.
func (s *Service) List(status string, limit int) ([]storage.HandoffPackage, error) {
	return s.store.ListHandoffs(status, limit)
}

// MarkOpened validates any target URL (strict http/https) and records opened state.
func (s *Service) MarkOpened(id string) (*storage.HandoffPackage, error) {
	h, err := s.store.GetHandoff(id)
	if err != nil || h == nil {
		return nil, errors.New("handoff not found")
	}
	if _, err := ValidateHTTPURL(h.URL); err != nil {
		return nil, err
	}
	if err := s.store.UpdateHandoffStatus(id, "opened"); err != nil {
		return nil, err
	}
	h.Status = "opened"
	return h, nil
}

// Dismiss marks a handoff dismissed and removes it from Universal Search.
func (s *Service) Dismiss(id string) error {
	return s.store.UpdateHandoffStatus(id, "dismissed")
}

// SaveToInbox converts a HandoffPackage into a persistent Bridge Inbox item.
func (s *Service) SaveToInbox(id string) (storage.InboxItem, error) {
	if s.inbox == nil {
		return storage.InboxItem{}, errors.New("inbox service unavailable")
	}
	h, err := s.store.GetHandoff(id)
	if err != nil || h == nil {
		return storage.InboxItem{}, errors.New("handoff not found")
	}
	var bodyParts []string
	if h.URL != "" {
		bodyParts = append(bodyParts, h.URL)
	}
	if h.SelectedText != "" {
		bodyParts = append(bodyParts, h.SelectedText)
	}
	if h.Note != "" {
		bodyParts = append(bodyParts, h.Note)
	}
	kind := "note"
	if h.URL != "" && h.SelectedText == "" && h.Note == "" {
		kind = "url"
	} else if h.FileRef != "" {
		kind = inbox.ClassifyTransferItemKind(h.FileRef, "file", "")
	}
	now := time.Now().UnixMilli()
	item := storage.InboxItem{
		ID:               uuid.NewString(),
		Kind:             kind,
		Title:            h.Title,
		Body:             strings.Join(bodyParts, "\n\n"),
		LocalPath:        h.FileRef,
		SourceDeviceID:   h.SourceDeviceID,
		SourceDeviceName: h.SourceDeviceName,
		SourceApp:        "Handoff",
		Tags:             h.Tags,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.store.UpsertInboxItem(item); err != nil {
		return storage.InboxItem{}, err
	}
	return item, nil
}

func deriveHandoffTitle(text string) string {
	for _, l := range strings.Split(text, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			if len(t) > 72 {
				return t[:72] + "..."
			}
			return t
		}
	}
	return "Shared Handoff"
}
