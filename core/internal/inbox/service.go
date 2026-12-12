package inbox

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bridge-connect/bridge/core/internal/intel"
	"github.com/bridge-connect/bridge/core/internal/storage"
	"github.com/google/uuid"
)

const DefaultTrashRetention = 30 * 24 * time.Hour

// Service coordinates Bridge Inbox ingestion, deduplication, tagging, and retention.
type Service struct {
	store *storage.Store
}

// NewService constructs an Inbox service backed by Store.
func NewService(store *storage.Store) *Service {
	return &Service{store: store}
}

// List returns filtered inbox items newest-updated first (pinned items first).
func (s *Service) List(filter storage.InboxFilter) ([]storage.InboxItem, error) {
	return s.store.ListInboxItems(filter)
}

// Get returns a single inbox item by ID.
func (s *Service) Get(id string) (*storage.InboxItem, error) {
	return s.store.GetInboxItem(id)
}

// CreateNote persists a user-authored note directly inside Bridge Inbox.
func (s *Service) CreateNote(title, body string, tags []string, deviceID, deviceName string) (storage.InboxItem, error) {
	cleanBody := strings.TrimSpace(body)
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		cleanTitle = deriveTextTitle(cleanBody, "Untitled note")
	}
	now := time.Now().UnixMilli()
	item := storage.InboxItem{
		ID:               uuid.NewString(),
		Kind:             "note",
		Title:            cleanTitle,
		Body:             cleanBody,
		SHA256:           hashText(cleanTitle + "\n" + cleanBody),
		MimeType:         "text/plain",
		SizeBytes:        int64(len(cleanBody)),
		SourceDeviceID:   deviceID,
		SourceDeviceName: deviceName,
		SourceApp:        "Bridge",
		Tags:             NormalizeTags(tags),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.store.UpsertInboxItem(item); err != nil {
		return storage.InboxItem{}, err
	}
	return item, nil
}

// IngestTransfer records completed incoming transfer items into Bridge Inbox,
// deduplicating identical SHA-256 payloads per kind.
func (s *Service) IngestTransfer(tr *storage.TransferRecord, mimeHints map[int]string) ([]storage.InboxItem, error) {
	if tr == nil || tr.Direction != "receive" || tr.Status != storage.StatusCompleted {
		return nil, nil
	}
	var out []storage.InboxItem
	for _, it := range tr.Items {
		if it.Status == "skipped" {
			continue
		}
		now := time.Now().UnixMilli()
		var item storage.InboxItem
		if tr.Kind == "text" || tr.Kind == "url" {
			kind := ClassifyTextKind(it.TextContent)
			sha := hashText(it.TextContent)
			item = storage.InboxItem{
				ID:               uuid.NewString(),
				Kind:             kind,
				Title:            deriveTextTitle(it.TextContent, "Shared "+kind),
				Body:             it.TextContent,
				SHA256:           sha,
				MimeType:         "text/plain",
				SizeBytes:        int64(len(it.TextContent)),
				SourceDeviceID:   tr.PeerDeviceID,
				SourceDeviceName: tr.PeerName,
				TransferID:       tr.ID,
				Tags:             []string{},
				CreatedAt:        now,
				UpdatedAt:        now,
			}
		} else {
			if it.FinalPath == "" && it.Status != "completed" {
				continue
			}
			kind := ClassifyTransferItemKind(it.RelPath, tr.Kind, mimeHints[it.ItemIndex])
			sha := it.SHA256Actual
			if sha == "" {
				sha = it.SHA256Expected
			}
			extractedBody := intel.ExtractTextFromFile(it.FinalPath)
			senderText := false
			if extractedBody == "" && it.TextContent != "" {
				// Sender-provided text layer (e.g. on-device OCR of a scanned PDF).
				extractedBody = intel.SanitizeIndexText(it.TextContent)
				senderText = extractedBody != ""
			}
			analysis := intel.AnalyzeText(filepath.Base(it.RelPath), extractedBody, kind)
			if senderText && !slices.Contains(analysis.SuggestedTags, "scanned") {
				analysis.SuggestedTags = append(analysis.SuggestedTags, "scanned")
			}
			item = storage.InboxItem{
				ID:               uuid.NewString(),
				Kind:             kind,
				Title:            filepath.Base(it.RelPath),
				Body:             extractedBody,
				RelPath:          it.RelPath,
				LocalPath:        it.FinalPath,
				SHA256:           sha,
				MimeType:         mimeHints[it.ItemIndex],
				SizeBytes:        it.SizeBytes,
				SourceDeviceID:   tr.PeerDeviceID,
				SourceDeviceName: tr.PeerName,
				TransferID:       tr.ID,
				Tags:             analysis.SuggestedTags,
				CreatedAt:        now,
				UpdatedAt:        now,
			}
		}

		saved, err := s.upsertWithDedup(item)
		if err != nil {
			return out, err
		}
		out = append(out, saved)
	}
	return out, nil
}

// IngestClipboard records a received clipboard entry in Bridge Inbox with deduplication.
func (s *Service) IngestClipboard(entry storage.ClipboardEntry, sourceApp string) (storage.InboxItem, error) {
	kind := entry.ContentType
	if kind == "" || kind == "text" {
		kind = "clipboard"
	}
	now := entry.CreatedAt
	if now <= 0 {
		now = time.Now().UnixMilli()
	}
	sha := entry.SHA256
	if sha == "" {
		sha = hashText(entry.Content)
	}
	item := storage.InboxItem{
		ID:               uuid.NewString(),
		Kind:             kind,
		Title:            deriveTextTitle(entry.Content, "Clipboard item"),
		Body:             entry.Content,
		SHA256:           sha,
		MimeType:         "text/plain",
		SizeBytes:        int64(len(entry.Content)),
		SourceDeviceID:   entry.PeerDeviceID,
		SourceDeviceName: entry.PeerName,
		SourceApp:        sourceApp,
		Tags:             []string{},
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	return s.upsertWithDedup(item)
}

func (s *Service) upsertWithDedup(item storage.InboxItem) (storage.InboxItem, error) {
	if item.SHA256 != "" {
		existing, err := s.store.FindActiveInboxBySHA256(item.SHA256, item.Kind)
		if err == nil && existing != nil {
			existing.UpdatedAt = item.UpdatedAt
			existing.SourceDeviceID = item.SourceDeviceID
			existing.SourceDeviceName = item.SourceDeviceName
			if item.LocalPath != "" {
				existing.LocalPath = item.LocalPath
			}
			if item.TransferID != "" {
				existing.TransferID = item.TransferID
			}
			existing.Archived = false
			if err := s.store.UpsertInboxItem(*existing); err != nil {
				return storage.InboxItem{}, err
			}
			return *existing, nil
		}
	}
	if err := s.store.UpsertInboxItem(item); err != nil {
		return storage.InboxItem{}, err
	}
	return item, nil
}

// SetPinned toggles pinned state.
func (s *Service) SetPinned(id string, pinned bool) error {
	return s.store.SetInboxPinned(id, pinned)
}

// SetArchived toggles archived state.
func (s *Service) SetArchived(id string, archived bool) error {
	return s.store.SetInboxArchived(id, archived)
}

// UpdateTags normalizes and stores tags on an item.
func (s *Service) UpdateTags(id string, tags []string) error {
	return s.store.UpdateInboxTags(id, NormalizeTags(tags))
}

// Trash moves an item to Trash.
func (s *Service) Trash(id string) error {
	return s.store.SoftDeleteInboxItem(id)
}

// Restore restores an item from Trash.
func (s *Service) Restore(id string) error {
	return s.store.RestoreInboxItem(id)
}

// DeletePermanent permanently removes an item.
func (s *Service) DeletePermanent(id string) error {
	return s.store.DeleteInboxItemPermanent(id)
}

// EmptyTrash removes all items in Trash permanently.
func (s *Service) EmptyTrash() (int64, error) {
	return s.store.PurgeDeletedInboxOlderThan(0)
}

// PurgeExpiredTrash deletes items in Trash older than the given retention duration.
func (s *Service) PurgeExpiredTrash(retention time.Duration) (int64, error) {
	if retention <= 0 {
		retention = DefaultTrashRetention
	}
	cutoff := time.Now().Add(-retention).UnixMilli()
	return s.store.PurgeDeletedInboxOlderThan(cutoff)
}

// ClassifyTransferItemKind maps file extensions or transfer kind onto canonical Inbox kinds.
func ClassifyTransferItemKind(relPath, transferKind, mimeType string) string {
	ext := strings.ToLower(filepath.Ext(relPath))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".heic", ".svg", ".bmp":
		return "image"
	case ".pdf", ".doc", ".docx", ".md", ".txt", ".csv", ".xlsx", ".pptx", ".rtf":
		return "document"
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".kt", ".java", ".rs", ".c", ".cpp", ".h", ".json", ".yaml", ".yml", ".toml", ".sh":
		return "code"
	}
	if strings.HasPrefix(mimeType, "image/") {
		return "image"
	}
	if transferKind == "folder" {
		return "file"
	}
	return "file"
}

// ClassifyTextKind distinguishes URLs, code snippets, and plain text.
func ClassifyTextKind(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "text"
	}
	if !strings.ContainsAny(trimmed, " \t\r\n") {
		if u, err := url.Parse(trimmed); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			return "url"
		}
	}
	lines := strings.Count(trimmed, "\n") + 1
	if lines >= 2 && (strings.Contains(trimmed, "{") || strings.Contains(trimmed, "func ") || strings.Contains(trimmed, "const ") || strings.Contains(trimmed, "import ") || strings.Contains(trimmed, "def ")) {
		return "code"
	}
	return "text"
}

// NormalizeTags trims, lowercases, and deduplicates tag labels.
func NormalizeTags(tags []string) []string {
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		t := strings.ToLower(strings.TrimSpace(raw))
		t = strings.TrimPrefix(t, "#")
		if t == "" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

func deriveTextTitle(body, fallback string) string {
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if len(t) > 72 {
			return t[:72] + "..."
		}
		return t
	}
	return fallback
}

func hashText(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
