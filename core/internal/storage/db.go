package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// ConflictPolicy defines how filename collisions are handled at the destination.
type ConflictPolicy string

const (
	ConflictRename   ConflictPolicy = "rename"
	ConflictSkip     ConflictPolicy = "skip"
	ConflictReplace  ConflictPolicy = "replace"
	ConflictKeepBoth ConflictPolicy = "keep_both"
)

// TransferStatus captures the lifecycle state of a transfer.
type TransferStatus string

const (
	StatusPendingApproval TransferStatus = "pending_approval"
	StatusQueued          TransferStatus = "queued"
	StatusInProgress      TransferStatus = "in_progress"
	StatusPaused          TransferStatus = "paused"
	StatusCompleted       TransferStatus = "completed"
	StatusFailed          TransferStatus = "failed"
	StatusCancelled       TransferStatus = "cancelled"
	StatusRejected        TransferStatus = "rejected"
)

// Settings holds persistent user preferences.
type Settings struct {
	DeviceName          string         `json:"deviceName"`
	DownloadDir         string         `json:"downloadDir"`
	Port                int            `json:"port"`
	ConflictPolicy      ConflictPolicy `json:"conflictPolicy"`
	AutoAcceptTrusted         bool           `json:"autoAcceptTrusted"`
	ClipboardSync             bool           `json:"clipboardSync"`
	AutoSyncScreenshots       bool           `json:"autoSyncScreenshots"`
	NotificationMirrorEnabled bool           `json:"notificationMirrorEnabled"`
	AutoCopyOTP               bool           `json:"autoCopyOtp"`
	QuietMode                 bool           `json:"quietMode"`
	LaunchAtStartup       bool           `json:"launchAtStartup"`
	ExcludedClipboardApps []string       `json:"excludedClipboardApps"`
	RemoteRelayEnabled    bool           `json:"remoteRelayEnabled"`
	RelayServerURL        string         `json:"relayServerUrl"`
}

// TrustedDevice represents a paired remote peer.
type TrustedDevice struct {
	DeviceID       string `json:"deviceId"`
	Name           string `json:"name"`
	OS             string `json:"os"`
	PublicKeyB64   string `json:"publicKeyB64"`
	CertSHA256     string `json:"certSha256"`
	LastIP         string `json:"lastIp"`
	Port           int    `json:"port"`
	Favorite       bool   `json:"favorite"`
	AutoAccept     bool   `json:"autoAccept"`
	AllowClipboard bool   `json:"allowClipboard"`
	Revoked        bool   `json:"revoked"`
	PairedAt       int64  `json:"pairedAt"`
	LastSeenAt     int64  `json:"lastSeenAt"`
}

// TransferItem stores metadata and chunk completion bitmap for one file or text item.
type TransferItem struct {
	ID            string `json:"id"`
	TransferID    string `json:"transferId"`
	ItemIndex     int    `json:"itemIndex"`
	RelPath       string `json:"relPath"`
	SourcePath    string `json:"sourcePath,omitempty"`
	SizeBytes     int64  `json:"sizeBytes"`
	SHA256Expected string `json:"sha256Expected"`
	SHA256Actual  string `json:"sha256Actual,omitempty"`
	ChunkSize     int64  `json:"chunkSize"`
	TotalChunks   int    `json:"totalChunks"`
	ChunkBitmap   []byte `json:"-"`
	ReceivedChunks int   `json:"receivedChunks"`
	StagingPath   string `json:"stagingPath,omitempty"`
	FinalPath     string `json:"finalPath,omitempty"`
	MimeType      string `json:"mimeType,omitempty"`
	TextContent   string `json:"textContent,omitempty"`
	Status        string `json:"status"`
}

// TransferRecord is the persistent parent record for a send/receive session.
type TransferRecord struct {
	ID               string         `json:"id"`
	Direction        string         `json:"direction"` // "send" | "receive"
	Kind             string         `json:"kind"`      // "file" | "folder" | "text" | "url"
	PeerDeviceID     string         `json:"peerDeviceId"`
	PeerName         string         `json:"peerName"`
	PeerAddr         string         `json:"peerAddr,omitempty"`
	Status           TransferStatus `json:"status"`
	ConflictPolicy   ConflictPolicy `json:"conflictPolicy"`
	TotalBytes       int64          `json:"totalBytes"`
	TransferredBytes int64          `json:"transferredBytes"`
	TotalFiles       int            `json:"totalFiles"`
	SpeedBytesPerSec int64          `json:"speedBytesPerSec"`
	ErrorMsg         string         `json:"errorMsg,omitempty"`
	CreatedAt        int64          `json:"createdAt"`
	UpdatedAt        int64          `json:"updatedAt"`
	CompletedAt      int64          `json:"completedAt,omitempty"`
	Items            []TransferItem `json:"items,omitempty"`
}

// ClipboardEntry records a synced or manually sent clipboard item.
type ClipboardEntry struct {
	ID           string `json:"id"`
	PeerDeviceID string `json:"peerDeviceId"`
	PeerName     string `json:"peerName"`
	Direction    string `json:"direction"` // "sent" | "received" | "local"
	ContentType  string `json:"contentType"` // "text" | "url" | "code"
	Content      string `json:"content"`
	SHA256       string `json:"sha256"`
	CreatedAt    int64  `json:"createdAt"`
}

// AuditLogEntry records a security-relevant event locally.
type AuditLogEntry struct {
	ID            int64  `json:"id"`
	EventType     string `json:"eventType"`
	ActorDeviceID string `json:"actorDeviceId"`
	Summary       string `json:"summary"`
	Severity      string `json:"severity"` // "info" | "warning" | "critical"
	CreatedAt     int64  `json:"createdAt"`
}

// InboxItem represents a unified Bridge Inbox entry.
type InboxItem struct {
	ID               string   `json:"id"`
	Kind             string   `json:"kind"` // "file" | "folder" | "image" | "document" | "url" | "text" | "note" | "code" | "clipboard"
	Title            string   `json:"title"`
	Body             string   `json:"body"`
	RelPath          string   `json:"relPath"`
	LocalPath        string   `json:"localPath"`
	SHA256           string   `json:"sha256"`
	MimeType         string   `json:"mimeType"`
	SizeBytes        int64    `json:"sizeBytes"`
	SourceDeviceID   string   `json:"sourceDeviceId"`
	SourceDeviceName string   `json:"sourceDeviceName"`
	SourceApp        string   `json:"sourceApp"`
	TransferID       string   `json:"transferId"`
	Tags             []string `json:"tags"`
	Pinned           bool     `json:"pinned"`
	Archived         bool     `json:"archived"`
	DeletedAt        int64    `json:"deletedAt,omitempty"`
	CreatedAt        int64    `json:"createdAt"`
	UpdatedAt        int64    `json:"updatedAt"`
}

// InboxFilter filters queries against inbox_items.
type InboxFilter struct {
	Query    string `json:"query"`
	Kind     string `json:"kind"`
	DeviceID string `json:"deviceId"`
	Tag      string `json:"tag"`
	View     string `json:"view"` // "all" | "pinned" | "archived" | "trash"
	Limit    int    `json:"limit"`
}

// HandoffPackage carries rich cross-device continuation context (browser tab, document, excerpt, note).
type HandoffPackage struct {
	ID                  string   `json:"id"`
	Direction           string   `json:"direction"`   // "send" | "receive"
	ContentType         string   `json:"contentType"` // "url" | "document" | "context"
	SourceDeviceID      string   `json:"sourceDeviceId"`
	SourceDeviceName    string   `json:"sourceDeviceName"`
	DestinationDeviceID string   `json:"destinationDeviceId"`
	Title               string   `json:"title"`
	URL                 string   `json:"url"`
	SelectedText        string   `json:"selectedText"`
	Note                string   `json:"note"`
	FileRef             string   `json:"fileRef"`
	Tags                []string `json:"tags"`
	Status              string   `json:"status"` // "active" | "opened" | "dismissed"
	CreatedAt           int64    `json:"createdAt"`
	UpdatedAt           int64    `json:"updatedAt"`
}

// SearchQuery filters queries against the local FTS5 universal search index.
type SearchQuery struct {
	Query      string `json:"query"`
	SourceType string `json:"sourceType"` // "" | "all" | "inbox" | "handoff" | "transfer" | "clipboard" | "device"
	DeviceID   string `json:"deviceId"`
	Limit      int    `json:"limit"`
}

// SearchResult is one ranked hit returned by Universal Search.
type SearchResult struct {
	ID         string  `json:"id"`
	SourceType string  `json:"sourceType"` // "inbox" | "handoff" | "transfer" | "clipboard" | "device"
	Kind       string  `json:"kind"`
	Title      string  `json:"title"`
	Snippet    string  `json:"snippet"`
	DeviceID   string  `json:"deviceId"`
	DeviceName string  `json:"deviceName"`
	Tags       string  `json:"tags"`
	TargetRef  string  `json:"targetRef"`
	CreatedAt  int64   `json:"createdAt"`
	Score      float64 `json:"score"`
}

// AutomationRule defines a local Trigger -> Condition -> Action rule.
type AutomationRule struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	Enabled        bool   `json:"enabled"`
	RequireConfirm bool   `json:"requireConfirm"`
	TriggerType    string `json:"triggerType"`  // "inbox_added" | "transfer_completed" | "handoff_received" | "clipboard_received"
	CondDeviceID   string `json:"condDeviceId"` // optional
	CondKind       string `json:"condKind"`     // optional
	CondContains   string `json:"condContains"` // optional substring match
	CondTag        string `json:"condTag"`      // optional tag match
	ActionType     string `json:"actionType"`   // "add_tag" | "pin_inbox" | "move_to_subfolder" | "save_to_inbox" | "open_url"
	ActionParam    string `json:"actionParam"`
	CreatedAt      int64  `json:"createdAt"`
	UpdatedAt      int64  `json:"updatedAt"`
}

// AutomationRun records a single execution (or confirmation request) of an AutomationRule.
type AutomationRun struct {
	ID          string `json:"id"`
	RuleID      string `json:"ruleId"`
	RuleName    string `json:"ruleName"`
	TriggerType string `json:"triggerType"`
	TargetID    string `json:"targetId"`
	TargetRef   string `json:"targetRef"`
	ActionType  string `json:"actionType"`
	ActionParam string `json:"actionParam"`
	Status      string `json:"status"` // "success" | "skipped" | "pending_confirm" | "rejected" | "failed"
	Summary     string `json:"summary"`
	ErrorMsg    string `json:"errorMsg,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
}

// ApprovedFolder represents an explicitly approved local directory shared read-only with paired devices.
type ApprovedFolder struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	LocalPath      string   `json:"localPath"`
	ReadOnly       bool     `json:"readOnly"`
	AllowedDevices []string `json:"allowedDevices"`
	CreatedAt      int64    `json:"createdAt"`
}

// AllowsPeer reports whether deviceID is authorized to browse or pull from this folder.
func (f ApprovedFolder) AllowsPeer(deviceID string) bool {
	if len(f.AllowedDevices) == 0 {
		return true
	}
	for _, id := range f.AllowedDevices {
		if id == deviceID {
			return true
		}
	}
	return false
}

// Store wraps SQLite persistence with WAL mode and strict foreign keys.
type Store struct {
	db *sql.DB
}

// Open opens or initializes the SQLite database in dataDir.
func Open(dataDir string) (*Store, error) {
	dbPath := filepath.Join(dataDir, "bridge.db")
	db, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	return s, nil
}

// Close closes the underlying database handle.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS schema_migrations (
	version INTEGER PRIMARY KEY,
	applied_at INTEGER NOT NULL
);`); err != nil {
		return err
	}

	migrations := []struct {
		version int
		sql     string
	}{
		{
			version: 1,
			sql: `
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS trusted_devices (
	device_id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	os TEXT NOT NULL,
	public_key_b64 TEXT NOT NULL,
	cert_sha256 TEXT NOT NULL,
	last_ip TEXT NOT NULL DEFAULT '',
	port INTEGER NOT NULL DEFAULT 53317,
	favorite INTEGER NOT NULL DEFAULT 0,
	auto_accept INTEGER NOT NULL DEFAULT 0,
	allow_clipboard INTEGER NOT NULL DEFAULT 0,
	revoked INTEGER NOT NULL DEFAULT 0,
	paired_at INTEGER NOT NULL,
	last_seen_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS transfers (
	id TEXT PRIMARY KEY,
	direction TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'file',
	peer_device_id TEXT NOT NULL,
	peer_name TEXT NOT NULL,
	peer_addr TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	conflict_policy TEXT NOT NULL DEFAULT 'rename',
	total_bytes INTEGER NOT NULL DEFAULT 0,
	transferred_bytes INTEGER NOT NULL DEFAULT 0,
	total_files INTEGER NOT NULL DEFAULT 0,
	error_msg TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	completed_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS transfer_items (
	id TEXT PRIMARY KEY,
	transfer_id TEXT NOT NULL REFERENCES transfers(id) ON DELETE CASCADE,
	item_index INTEGER NOT NULL,
	rel_path TEXT NOT NULL,
	source_path TEXT NOT NULL DEFAULT '',
	size_bytes INTEGER NOT NULL,
	sha256_expected TEXT NOT NULL,
	sha256_actual TEXT NOT NULL DEFAULT '',
	chunk_size INTEGER NOT NULL,
	total_chunks INTEGER NOT NULL,
	chunk_bitmap BLOB NOT NULL,
	received_chunks INTEGER NOT NULL DEFAULT 0,
	staging_path TEXT NOT NULL DEFAULT '',
	final_path TEXT NOT NULL DEFAULT '',
	mime_type TEXT NOT NULL DEFAULT '',
	text_content TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_transfer_items_transfer_id ON transfer_items(transfer_id, item_index);
CREATE INDEX IF NOT EXISTS idx_transfers_created ON transfers(created_at DESC);

CREATE TABLE IF NOT EXISTS clipboard_history (
	id TEXT PRIMARY KEY,
	peer_device_id TEXT NOT NULL,
	peer_name TEXT NOT NULL,
	direction TEXT NOT NULL,
	content_type TEXT NOT NULL,
	content TEXT NOT NULL,
	sha256 TEXT NOT NULL,
	created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_clipboard_created ON clipboard_history(created_at DESC);`,
		},
		{
			version: 2,
			sql: `
CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	event_type TEXT NOT NULL,
	actor_device_id TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL,
	severity TEXT NOT NULL DEFAULT 'info',
	created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_logs(created_at DESC);`,
		},
		{
			version: 3,
			sql: `
CREATE TABLE IF NOT EXISTS inbox_items (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	title TEXT NOT NULL,
	body TEXT NOT NULL DEFAULT '',
	rel_path TEXT NOT NULL DEFAULT '',
	local_path TEXT NOT NULL DEFAULT '',
	sha256 TEXT NOT NULL DEFAULT '',
	mime_type TEXT NOT NULL DEFAULT '',
	size_bytes INTEGER NOT NULL DEFAULT 0,
	source_device_id TEXT NOT NULL DEFAULT '',
	source_device_name TEXT NOT NULL DEFAULT '',
	source_app TEXT NOT NULL DEFAULT '',
	transfer_id TEXT NOT NULL DEFAULT '',
	tags_json TEXT NOT NULL DEFAULT '[]',
	pinned INTEGER NOT NULL DEFAULT 0,
	archived INTEGER NOT NULL DEFAULT 0,
	deleted_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_inbox_created ON inbox_items(pinned DESC, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_inbox_state ON inbox_items(deleted_at, archived);
CREATE INDEX IF NOT EXISTS idx_inbox_sha256 ON inbox_items(sha256);`,
		},
		{
			version: 4,
			sql: `
CREATE TABLE IF NOT EXISTS handoffs (
	id TEXT PRIMARY KEY,
	direction TEXT NOT NULL,
	content_type TEXT NOT NULL,
	source_device_id TEXT NOT NULL DEFAULT '',
	source_device_name TEXT NOT NULL DEFAULT '',
	destination_device_id TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	url TEXT NOT NULL DEFAULT '',
	selected_text TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	file_ref TEXT NOT NULL DEFAULT '',
	tags_json TEXT NOT NULL DEFAULT '[]',
	status TEXT NOT NULL DEFAULT 'active',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_handoffs_updated ON handoffs(updated_at DESC);

CREATE VIRTUAL TABLE IF NOT EXISTS universal_fts USING fts5(
	doc_id UNINDEXED,
	source_type UNINDEXED,
	kind UNINDEXED,
	device_id UNINDEXED,
	target_ref UNINDEXED,
	created_at UNINDEXED,
	title,
	body,
	tags,
	device_name,
	tokenize='unicode61 remove_diacritics 2'
);`,
		},
		{
			version: 5,
			sql: `
CREATE TABLE IF NOT EXISTS automation_rules (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 0,
	require_confirm INTEGER NOT NULL DEFAULT 0,
	trigger_type TEXT NOT NULL,
	cond_device_id TEXT NOT NULL DEFAULT '',
	cond_kind TEXT NOT NULL DEFAULT '',
	cond_contains TEXT NOT NULL DEFAULT '',
	cond_tag TEXT NOT NULL DEFAULT '',
	action_type TEXT NOT NULL,
	action_param TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS automation_runs (
	id TEXT PRIMARY KEY,
	rule_id TEXT NOT NULL,
	rule_name TEXT NOT NULL,
	trigger_type TEXT NOT NULL,
	target_id TEXT NOT NULL DEFAULT '',
	target_ref TEXT NOT NULL DEFAULT '',
	action_type TEXT NOT NULL,
	action_param TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	summary TEXT NOT NULL DEFAULT '',
	error_msg TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_automation_runs_created ON automation_runs(created_at DESC);`,
		},
		{
			version: 6,
			sql: `
CREATE TABLE IF NOT EXISTS approved_folders (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	local_path TEXT NOT NULL,
	read_only INTEGER NOT NULL DEFAULT 1,
	allowed_devices_json TEXT NOT NULL DEFAULT '[]',
	created_at INTEGER NOT NULL
);`,
		},
		{
			version: 7,
			sql: `
CREATE TABLE IF NOT EXISTS universal_fts_map (
	doc_id TEXT PRIMARY KEY,
	fts_rowid INTEGER NOT NULL
);
INSERT OR REPLACE INTO universal_fts_map(doc_id, fts_rowid)
SELECT doc_id, rowid FROM universal_fts;`,
		},
	}

	for _, m := range migrations {
		var exists int
		if err := s.db.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, m.version).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration v%d: %w", m.version, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)`, m.version, time.Now().UnixMilli()); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// GetSettings loads stored settings merged over the provided defaults.
func (s *Store) GetSettings(defaults Settings) (Settings, error) {
	var raw string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = 'app_settings'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	out := defaults
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return defaults, err
	}
	return out, nil
}

// SaveSettings persists application settings.
func (s *Store) SaveSettings(cfg Settings) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO settings(key, value) VALUES('app_settings', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(raw))
	return err
}

// GetKV reads a raw configuration string from the key-value settings table.
func (s *Store) GetKV(key string) (string, error) {
	var val string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return val, err
}

// SetKV writes a raw configuration string into the key-value settings table.
func (s *Store) SetKV(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// UpsertTrustedDevice inserts or updates a trusted device record.
func (s *Store) UpsertTrustedDevice(d TrustedDevice) error {
	_, err := s.db.Exec(`
INSERT INTO trusted_devices(
	device_id, name, os, public_key_b64, cert_sha256, last_ip, port,
	favorite, auto_accept, allow_clipboard, revoked, paired_at, last_seen_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(device_id) DO UPDATE SET
	name = excluded.name,
	os = excluded.os,
	public_key_b64 = excluded.public_key_b64,
	cert_sha256 = excluded.cert_sha256,
	last_ip = CASE WHEN excluded.last_ip != '' THEN excluded.last_ip ELSE trusted_devices.last_ip END,
	port = CASE WHEN excluded.port > 0 THEN excluded.port ELSE trusted_devices.port END,
	favorite = excluded.favorite,
	auto_accept = excluded.auto_accept,
	allow_clipboard = excluded.allow_clipboard,
	revoked = excluded.revoked,
	last_seen_at = excluded.last_seen_at`,
		d.DeviceID, d.Name, d.OS, d.PublicKeyB64, d.CertSHA256, d.LastIP, d.Port,
		boolToInt(d.Favorite), boolToInt(d.AutoAccept), boolToInt(d.AllowClipboard),
		boolToInt(d.Revoked), d.PairedAt, d.LastSeenAt,
	)
	if err != nil {
		return err
	}
	if !d.Revoked {
		_ = s.upsertFTSEntry(s.db, "device:"+d.DeviceID, "device", d.OS, d.DeviceID, d.DeviceID, d.LastSeenAt, d.Name, d.OS+" "+d.LastIP, "device", d.Name)
	} else {
		_ = s.deleteFTSEntry(s.db, "device:"+d.DeviceID)
	}
	return nil
}

// GetTrustedDevice retrieves a device by ID.
func (s *Store) GetTrustedDevice(deviceID string) (*TrustedDevice, error) {
	row := s.db.QueryRow(`
SELECT device_id, name, os, public_key_b64, cert_sha256, last_ip, port,
       favorite, auto_accept, allow_clipboard, revoked, paired_at, last_seen_at
FROM trusted_devices WHERE device_id = ?`, deviceID)
	d, err := scanDevice(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// ListTrustedDevices returns all paired devices (non-revoked first).
func (s *Store) ListTrustedDevices(includeRevoked bool) ([]TrustedDevice, error) {
	q := `
SELECT device_id, name, os, public_key_b64, cert_sha256, last_ip, port,
       favorite, auto_accept, allow_clipboard, revoked, paired_at, last_seen_at
FROM trusted_devices`
	if !includeRevoked {
		q += ` WHERE revoked = 0`
	}
	q += ` ORDER BY favorite DESC, last_seen_at DESC`

	rows, err := s.db.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TrustedDevice
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// RevokeDevice marks a paired device as revoked so future mTLS requests are rejected immediately.
func (s *Store) RevokeDevice(deviceID string) error {
	if _, err := s.db.Exec(`UPDATE trusted_devices SET revoked = 1, auto_accept = 0, allow_clipboard = 0 WHERE device_id = ?`, deviceID); err != nil {
		return err
	}
	_ = s.deleteFTSEntry(s.db, "device:"+deviceID)
	return nil
}

// DeleteDevice permanently removes a device record.
func (s *Store) DeleteDevice(deviceID string) error {
	if _, err := s.db.Exec(`DELETE FROM trusted_devices WHERE device_id = ?`, deviceID); err != nil {
		return err
	}
	_ = s.deleteFTSEntry(s.db, "device:"+deviceID)
	return nil
}

// CreateTransfer persists a new transfer record and all its items atomically.
func (s *Store) CreateTransfer(tr TransferRecord) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.Exec(`
INSERT INTO transfers(
	id, direction, kind, peer_device_id, peer_name, peer_addr, status, conflict_policy,
	total_bytes, transferred_bytes, total_files, error_msg, created_at, updated_at, completed_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tr.ID, tr.Direction, tr.Kind, tr.PeerDeviceID, tr.PeerName, tr.PeerAddr, string(tr.Status), string(tr.ConflictPolicy),
		tr.TotalBytes, tr.TransferredBytes, tr.TotalFiles, tr.ErrorMsg, tr.CreatedAt, tr.UpdatedAt, tr.CompletedAt,
	)
	if err != nil {
		return err
	}

	for _, item := range tr.Items {
		bitmap := item.ChunkBitmap
		if bitmap == nil {
			bitmap = make([]byte, (item.TotalChunks+7)/8)
		}
		_, err = tx.Exec(`
INSERT INTO transfer_items(
	id, transfer_id, item_index, rel_path, source_path, size_bytes, sha256_expected,
	sha256_actual, chunk_size, total_chunks, chunk_bitmap, received_chunks,
	staging_path, final_path, mime_type, text_content, status
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			item.ID, tr.ID, item.ItemIndex, item.RelPath, item.SourcePath, item.SizeBytes, item.SHA256Expected,
			item.SHA256Actual, item.ChunkSize, item.TotalChunks, bitmap, item.ReceivedChunks,
			item.StagingPath, item.FinalPath, item.MimeType, item.TextContent, item.Status,
		)
		if err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.syncTransferFTS(tr)
	return nil
}

// GetTransfer retrieves a transfer and its items.
func (s *Store) GetTransfer(transferID string) (*TransferRecord, error) {
	row := s.db.QueryRow(`
SELECT id, direction, kind, peer_device_id, peer_name, peer_addr, status, conflict_policy,
       total_bytes, transferred_bytes, total_files, error_msg, created_at, updated_at, completed_at
FROM transfers WHERE id = ?`, transferID)

	var tr TransferRecord
	var status, policy string
	err := row.Scan(
		&tr.ID, &tr.Direction, &tr.Kind, &tr.PeerDeviceID, &tr.PeerName, &tr.PeerAddr, &status, &policy,
		&tr.TotalBytes, &tr.TransferredBytes, &tr.TotalFiles, &tr.ErrorMsg, &tr.CreatedAt, &tr.UpdatedAt, &tr.CompletedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	tr.Status = TransferStatus(status)
	tr.ConflictPolicy = ConflictPolicy(policy)

	items, err := s.getTransferItems(tr.ID)
	if err != nil {
		return nil, err
	}
	tr.Items = items
	return &tr, nil
}

func (s *Store) getTransferItems(transferID string) ([]TransferItem, error) {
	rows, err := s.db.Query(`
SELECT id, transfer_id, item_index, rel_path, source_path, size_bytes, sha256_expected,
       sha256_actual, chunk_size, total_chunks, chunk_bitmap, received_chunks,
       staging_path, final_path, mime_type, text_content, status
FROM transfer_items WHERE transfer_id = ? ORDER BY item_index ASC`, transferID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []TransferItem
	for rows.Next() {
		var it TransferItem
		if err := rows.Scan(
			&it.ID, &it.TransferID, &it.ItemIndex, &it.RelPath, &it.SourcePath, &it.SizeBytes,
			&it.SHA256Expected, &it.SHA256Actual, &it.ChunkSize, &it.TotalChunks, &it.ChunkBitmap,
			&it.ReceivedChunks, &it.StagingPath, &it.FinalPath, &it.MimeType, &it.TextContent, &it.Status,
		); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// ListTransfers returns recent transfers with optional search query filtering.
func (s *Store) ListTransfers(query string, limit int) ([]TransferRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if query != "" {
		like := "%" + query + "%"
		rows, err = s.db.Query(`
SELECT DISTINCT t.id, t.direction, t.kind, t.peer_device_id, t.peer_name, t.peer_addr, t.status, t.conflict_policy,
       t.total_bytes, t.transferred_bytes, t.total_files, t.error_msg, t.created_at, t.updated_at, t.completed_at
FROM transfers t
LEFT JOIN transfer_items i ON i.transfer_id = t.id
WHERE t.peer_name LIKE ? OR i.rel_path LIKE ? OR t.id LIKE ?
ORDER BY t.created_at DESC LIMIT ?`, like, like, like, limit)
	} else {
		rows, err = s.db.Query(`
SELECT id, direction, kind, peer_device_id, peer_name, peer_addr, status, conflict_policy,
       total_bytes, transferred_bytes, total_files, error_msg, created_at, updated_at, completed_at
FROM transfers ORDER BY created_at DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []TransferRecord
	for rows.Next() {
		var tr TransferRecord
		var status, policy string
		if err := rows.Scan(
			&tr.ID, &tr.Direction, &tr.Kind, &tr.PeerDeviceID, &tr.PeerName, &tr.PeerAddr, &status, &policy,
			&tr.TotalBytes, &tr.TransferredBytes, &tr.TotalFiles, &tr.ErrorMsg, &tr.CreatedAt, &tr.UpdatedAt, &tr.CompletedAt,
		); err != nil {
			return nil, err
		}
		tr.Status = TransferStatus(status)
		tr.ConflictPolicy = ConflictPolicy(policy)
		list = append(list, tr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range list {
		items, err := s.getTransferItems(list[i].ID)
		if err != nil {
			return nil, err
		}
		list[i].Items = items
	}
	return list, nil
}

// UpdateTransferStatus updates status, transferred bytes, and error message.
func (s *Store) UpdateTransferStatus(transferID string, status TransferStatus, transferredBytes int64, errMsg string) error {
	now := time.Now().UnixMilli()
	completedAt := int64(0)
	if status == StatusCompleted {
		completedAt = now
	}
	_, err := s.db.Exec(`
UPDATE transfers
SET status = ?,
    transferred_bytes = CASE WHEN ? >= 0 THEN ? ELSE transferred_bytes END,
    error_msg = ?,
    updated_at = ?,
    completed_at = CASE WHEN ? > 0 THEN ? ELSE completed_at END
WHERE id = ?`,
		string(status), transferredBytes, transferredBytes, errMsg, now, completedAt, completedAt, transferID,
	)
	return err
}

// MarkChunkReceived updates a transfer item's chunk bitmap and parent progress atomically.
func (s *Store) MarkChunkReceived(transferID string, itemIndex, chunkIndex int, chunkBytes int64) (alreadySet bool, receivedChunks int, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, 0, err
	}
	defer tx.Rollback()

	var itemID string
	var bitmap []byte
	var totalChunks int
	var curReceived int
	err = tx.QueryRow(`
SELECT id, chunk_bitmap, total_chunks, received_chunks
FROM transfer_items WHERE transfer_id = ? AND item_index = ?`,
		transferID, itemIndex,
	).Scan(&itemID, &bitmap, &totalChunks, &curReceived)
	if err != nil {
		return false, 0, err
	}
	if chunkIndex < 0 || chunkIndex >= totalChunks {
		return false, 0, fmt.Errorf("chunk index %d out of range [0,%d)", chunkIndex, totalChunks)
	}

	byteIdx := chunkIndex / 8
	bitMask := byte(1 << uint(chunkIndex%8))
	if byteIdx >= len(bitmap) {
		grown := make([]byte, (totalChunks+7)/8)
		copy(grown, bitmap)
		bitmap = grown
	}
	if bitmap[byteIdx]&bitMask != 0 {
		return true, curReceived, nil
	}

	bitmap[byteIdx] |= bitMask
	curReceived++

	if _, err := tx.Exec(`UPDATE transfer_items SET chunk_bitmap = ?, received_chunks = ?, status = 'in_progress' WHERE id = ?`,
		bitmap, curReceived, itemID,
	); err != nil {
		return false, 0, err
	}

	now := time.Now().UnixMilli()
	if _, err := tx.Exec(`UPDATE transfers SET transferred_bytes = transferred_bytes + ?, updated_at = ? WHERE id = ?`,
		chunkBytes, now, transferID,
	); err != nil {
		return false, 0, err
	}

	if err := tx.Commit(); err != nil {
		return false, 0, err
	}
	return false, curReceived, nil
}

// UpdateTransferItemFinal records the verified SHA-256 and final destination path for a completed item.
func (s *Store) UpdateTransferItemFinal(itemID, sha256Actual, finalPath, status string) error {
	_, err := s.db.Exec(`UPDATE transfer_items SET sha256_actual = ?, final_path = ?, status = ? WHERE id = ?`,
		sha256Actual, finalPath, status, itemID)
	return err
}

// AddClipboardEntry stores a clipboard entry in history (keeping up to 200 recent entries).
func (s *Store) AddClipboardEntry(entry ClipboardEntry) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.Exec(`
INSERT INTO clipboard_history(id, peer_device_id, peer_name, direction, content_type, content, sha256, created_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID, entry.PeerDeviceID, entry.PeerName, entry.Direction, entry.ContentType, entry.Content, entry.SHA256, entry.CreatedAt,
	)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`DELETE FROM clipboard_history WHERE id NOT IN (SELECT id FROM clipboard_history ORDER BY created_at DESC LIMIT 200)`)
	if err != nil {
		return err
	}
	_ = s.upsertFTSEntry(tx, "clipboard:"+entry.ID, "clipboard", entry.ContentType, entry.PeerDeviceID, entry.Content, entry.CreatedAt, firstLineText(entry.Content, "Clipboard item"), entry.Content, entry.ContentType, entry.PeerName)
	return tx.Commit()
}

// ListClipboardEntries returns recent clipboard entries.
func (s *Store) ListClipboardEntries(limit int) ([]ClipboardEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`
SELECT id, peer_device_id, peer_name, direction, content_type, content, sha256, created_at
FROM clipboard_history ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ClipboardEntry
	for rows.Next() {
		var e ClipboardEntry
		if err := rows.Scan(&e.ID, &e.PeerDeviceID, &e.PeerName, &e.Direction, &e.ContentType, &e.Content, &e.SHA256, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// UpdateTransferConflictPolicy updates the conflict policy on a pending transfer.
func (s *Store) UpdateTransferConflictPolicy(transferID string, policy ConflictPolicy) error {
	if policy == "" {
		return nil
	}
	_, err := s.db.Exec(`UPDATE transfers SET conflict_policy = ?, updated_at = ? WHERE id = ?`,
		string(policy), time.Now().UnixMilli(), transferID)
	return err
}

// RecoverInterruptedTransfers transitions active transfers left behind by an unclean restart
// to StatusPaused so they can be resumed safely without re-sending committed chunks.
func (s *Store) RecoverInterruptedTransfers() (int64, error) {
	now := time.Now().UnixMilli()
	res, err := s.db.Exec(`
UPDATE transfers
SET status = ?, error_msg = ?, updated_at = ?
WHERE status IN (?, ?)`,
		string(StatusPaused), "interrupted by restart — ready to resume", now,
		string(StatusInProgress), string(StatusQueued),
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RecordAuditLog appends a security-audit event and retains the latest 1,000 entries.
func (s *Store) RecordAuditLog(eventType, actorDeviceID, summary, severity string) error {
	if severity == "" {
		severity = "info"
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(
		`INSERT INTO audit_logs(event_type, actor_device_id, summary, severity, created_at) VALUES(?, ?, ?, ?, ?)`,
		eventType, actorDeviceID, summary, severity, time.Now().UnixMilli(),
	); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM audit_logs WHERE id NOT IN (SELECT id FROM audit_logs ORDER BY id DESC LIMIT 1000)`); err != nil {
		return err
	}
	return tx.Commit()
}

// ListAuditLogs returns recent security audit entries newest-first.
func (s *Store) ListAuditLogs(limit int) ([]AuditLogEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`
SELECT id, event_type, actor_device_id, summary, severity, created_at
FROM audit_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AuditLogEntry
	for rows.Next() {
		var a AuditLogEntry
		if err := rows.Scan(&a.ID, &a.EventType, &a.ActorDeviceID, &a.Summary, &a.Severity, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// UpsertInboxItem inserts or updates an inbox item.
func (s *Store) UpsertInboxItem(item InboxItem) error {
	tags := item.Tags
	if tags == nil {
		tags = []string{}
	}
	tagsJSON, err := json.Marshal(tags)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
INSERT INTO inbox_items(
	id, kind, title, body, rel_path, local_path, sha256, mime_type, size_bytes,
	source_device_id, source_device_name, source_app, transfer_id, tags_json,
	pinned, archived, deleted_at, created_at, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	kind = excluded.kind,
	title = excluded.title,
	body = excluded.body,
	rel_path = excluded.rel_path,
	local_path = excluded.local_path,
	sha256 = excluded.sha256,
	mime_type = excluded.mime_type,
	size_bytes = excluded.size_bytes,
	source_device_id = excluded.source_device_id,
	source_device_name = excluded.source_device_name,
	source_app = excluded.source_app,
	transfer_id = excluded.transfer_id,
	tags_json = excluded.tags_json,
	pinned = excluded.pinned,
	archived = excluded.archived,
	deleted_at = excluded.deleted_at,
	updated_at = excluded.updated_at`,
		item.ID, item.Kind, item.Title, item.Body, item.RelPath, item.LocalPath, item.SHA256, item.MimeType, item.SizeBytes,
		item.SourceDeviceID, item.SourceDeviceName, item.SourceApp, item.TransferID, string(tagsJSON),
		boolToInt(item.Pinned), boolToInt(item.Archived), item.DeletedAt, item.CreatedAt, item.UpdatedAt,
	)
	if err != nil {
		return err
	}
	if item.DeletedAt > 0 {
		_ = s.deleteFTSEntry(s.db, "inbox:"+item.ID)
	} else {
		targetRef := item.Body
		if targetRef == "" {
			targetRef = item.LocalPath
		}
		_ = s.upsertFTSEntry(s.db, "inbox:"+item.ID, "inbox", item.Kind, item.SourceDeviceID, targetRef, item.UpdatedAt, item.Title, strings.TrimSpace(item.Body+"\n"+item.RelPath+"\n"+item.LocalPath), strings.Join(tags, " "), item.SourceDeviceName)
	}
	return nil
}

// GetInboxItem returns a single inbox item by ID.
func (s *Store) GetInboxItem(id string) (*InboxItem, error) {
	row := s.db.QueryRow(`
SELECT id, kind, title, body, rel_path, local_path, sha256, mime_type, size_bytes,
	source_device_id, source_device_name, source_app, transfer_id, tags_json,
	pinned, archived, deleted_at, created_at, updated_at
FROM inbox_items WHERE id = ?`, id)
	it, err := scanInboxItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// FindActiveInboxBySHA256 finds an active (non-deleted) item matching a SHA-256 and kind for deduplication.
func (s *Store) FindActiveInboxBySHA256(sha, kind string) (*InboxItem, error) {
	if sha == "" {
		return nil, nil
	}
	row := s.db.QueryRow(`
SELECT id, kind, title, body, rel_path, local_path, sha256, mime_type, size_bytes,
	source_device_id, source_device_name, source_app, transfer_id, tags_json,
	pinned, archived, deleted_at, created_at, updated_at
FROM inbox_items WHERE sha256 = ? AND kind = ? AND deleted_at = 0 ORDER BY updated_at DESC LIMIT 1`, sha, kind)
	it, err := scanInboxItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// ListInboxItems returns inbox items matching filter criteria, pinned first then newest-updated.
func (s *Store) ListInboxItems(f InboxFilter) ([]InboxItem, error) {
	if f.Limit <= 0 {
		f.Limit = 200
	}
	view := f.View
	if view == "" {
		view = "all"
	}

	var clauses []string
	var args []any

	switch view {
	case "trash":
		clauses = append(clauses, "deleted_at > 0")
	case "archived":
		clauses = append(clauses, "deleted_at = 0 AND archived = 1")
	case "pinned":
		clauses = append(clauses, "deleted_at = 0 AND pinned = 1")
	default:
		clauses = append(clauses, "deleted_at = 0 AND archived = 0")
	}

	if f.Kind != "" && f.Kind != "all" {
		clauses = append(clauses, "kind = ?")
		args = append(args, f.Kind)
	}
	if f.DeviceID != "" {
		clauses = append(clauses, "source_device_id = ?")
		args = append(args, f.DeviceID)
	}

	sqlStr := `
SELECT id, kind, title, body, rel_path, local_path, sha256, mime_type, size_bytes,
	source_device_id, source_device_name, source_app, transfer_id, tags_json,
	pinned, archived, deleted_at, created_at, updated_at
FROM inbox_items WHERE ` + strings.Join(clauses, " AND ") + `
ORDER BY pinned DESC, updated_at DESC LIMIT ?`
	args = append(args, f.Limit)

	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	needle := strings.ToLower(strings.TrimSpace(f.Query))
	tagNeedle := strings.ToLower(strings.TrimSpace(f.Tag))

	var out []InboxItem
	for rows.Next() {
		it, err := scanInboxItem(rows)
		if err != nil {
			return nil, err
		}
		if tagNeedle != "" {
			matchedTag := false
			for _, t := range it.Tags {
				if strings.ToLower(t) == tagNeedle {
					matchedTag = true
					break
				}
			}
			if !matchedTag {
				continue
			}
		}
		if needle != "" {
			hay := strings.ToLower(it.Title + "\n" + it.Body + "\n" + it.RelPath + "\n" + it.SourceDeviceName + "\n" + strings.Join(it.Tags, " "))
			if !strings.Contains(hay, needle) {
				continue
			}
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetInboxPinned pins or unpins an inbox item.
func (s *Store) SetInboxPinned(id string, pinned bool) error {
	_, err := s.db.Exec(`UPDATE inbox_items SET pinned = ?, updated_at = ? WHERE id = ?`, boolToInt(pinned), time.Now().UnixMilli(), id)
	return err
}

// SetInboxArchived archives or unarchives an inbox item.
func (s *Store) SetInboxArchived(id string, archived bool) error {
	_, err := s.db.Exec(`UPDATE inbox_items SET archived = ?, updated_at = ? WHERE id = ?`, boolToInt(archived), time.Now().UnixMilli(), id)
	return err
}

// UpdateInboxTags replaces the tag list on an inbox item.
func (s *Store) UpdateInboxTags(id string, tags []string) error {
	if tags == nil {
		tags = []string{}
	}
	raw, err := json.Marshal(tags)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE inbox_items SET tags_json = ?, updated_at = ? WHERE id = ?`, string(raw), time.Now().UnixMilli(), id); err != nil {
		return err
	}
	if it, err := s.GetInboxItem(id); err == nil && it != nil && it.DeletedAt == 0 {
		_ = s.UpsertInboxItem(*it)
	}
	return nil
}

// SoftDeleteInboxItem moves an inbox item into Trash.
func (s *Store) SoftDeleteInboxItem(id string) error {
	now := time.Now().UnixMilli()
	if _, err := s.db.Exec(`UPDATE inbox_items SET deleted_at = ?, pinned = 0, updated_at = ? WHERE id = ?`, now, now, id); err != nil {
		return err
	}
	_ = s.deleteFTSEntry(s.db, "inbox:"+id)
	return nil
}

// RestoreInboxItem restores an item from Trash.
func (s *Store) RestoreInboxItem(id string) error {
	if _, err := s.db.Exec(`UPDATE inbox_items SET deleted_at = 0, archived = 0, updated_at = ? WHERE id = ?`, time.Now().UnixMilli(), id); err != nil {
		return err
	}
	if it, err := s.GetInboxItem(id); err == nil && it != nil {
		_ = s.UpsertInboxItem(*it)
	}
	return nil
}

// DeleteInboxItemPermanent permanently removes an item from SQLite.
func (s *Store) DeleteInboxItemPermanent(id string) error {
	if _, err := s.db.Exec(`DELETE FROM inbox_items WHERE id = ?`, id); err != nil {
		return err
	}
	_ = s.deleteFTSEntry(s.db, "inbox:"+id)
	return nil
}

// PurgeDeletedInboxOlderThan permanently removes trashed items older than cutoffUnixMs (or all if cutoffUnixMs <= 0).
func (s *Store) PurgeDeletedInboxOlderThan(cutoffUnixMs int64) (int64, error) {
	var res sql.Result
	var err error
	if cutoffUnixMs <= 0 {
		res, err = s.db.Exec(`DELETE FROM inbox_items WHERE deleted_at > 0`)
	} else {
		res, err = s.db.Exec(`DELETE FROM inbox_items WHERE deleted_at > 0 AND deleted_at < ?`, cutoffUnixMs)
	}
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func scanInboxItem(s scanner) (InboxItem, error) {
	var it InboxItem
	var tagsRaw string
	var pinned, archived int
	err := s.Scan(
		&it.ID, &it.Kind, &it.Title, &it.Body, &it.RelPath, &it.LocalPath, &it.SHA256, &it.MimeType, &it.SizeBytes,
		&it.SourceDeviceID, &it.SourceDeviceName, &it.SourceApp, &it.TransferID, &tagsRaw,
		&pinned, &archived, &it.DeletedAt, &it.CreatedAt, &it.UpdatedAt,
	)
	if err != nil {
		return it, err
	}
	it.Pinned = pinned != 0
	it.Archived = archived != 0
	_ = json.Unmarshal([]byte(tagsRaw), &it.Tags)
	if it.Tags == nil {
		it.Tags = []string{}
	}
	return it, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanDevice(s scanner) (TrustedDevice, error) {
	var d TrustedDevice
	var fav, autoAcc, allowClip, revoked int
	err := s.Scan(
		&d.DeviceID, &d.Name, &d.OS, &d.PublicKeyB64, &d.CertSHA256, &d.LastIP, &d.Port,
		&fav, &autoAcc, &allowClip, &revoked, &d.PairedAt, &d.LastSeenAt,
	)
	if err != nil {
		return d, err
	}
	d.Favorite = fav != 0
	d.AutoAccept = autoAcc != 0
	d.AllowClipboard = allowClip != 0
	d.Revoked = revoked != 0
	return d, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UpsertHandoff saves or updates a HandoffPackage and synchronizes universal_fts.
func (s *Store) UpsertHandoff(h HandoffPackage) error {
	tags := h.Tags
	if tags == nil {
		tags = []string{}
	}
	tagsJSON, err := json.Marshal(tags)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
INSERT INTO handoffs(
	id, direction, content_type, source_device_id, source_device_name, destination_device_id,
	title, url, selected_text, note, file_ref, tags_json, status, created_at, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	status = excluded.status,
	title = excluded.title,
	url = excluded.url,
	selected_text = excluded.selected_text,
	note = excluded.note,
	file_ref = excluded.file_ref,
	tags_json = excluded.tags_json,
	updated_at = excluded.updated_at`,
		h.ID, h.Direction, h.ContentType, h.SourceDeviceID, h.SourceDeviceName, h.DestinationDeviceID,
		h.Title, h.URL, h.SelectedText, h.Note, h.FileRef, string(tagsJSON), h.Status, h.CreatedAt, h.UpdatedAt,
	)
	if err != nil {
		return err
	}
	if h.Status == "dismissed" {
		_ = s.deleteFTSEntry(s.db, "handoff:"+h.ID)
	} else {
		targetRef := h.URL
		if targetRef == "" {
			targetRef = h.FileRef
		}
		body := strings.TrimSpace(strings.Join([]string{h.URL, h.SelectedText, h.Note, h.FileRef}, "\n"))
		_ = s.upsertFTSEntry(s.db, "handoff:"+h.ID, "handoff", h.ContentType, h.SourceDeviceID, targetRef, h.UpdatedAt, h.Title, body, strings.Join(tags, " "), h.SourceDeviceName)
	}
	return nil
}

// GetHandoff loads a single handoff package by ID.
func (s *Store) GetHandoff(id string) (*HandoffPackage, error) {
	row := s.db.QueryRow(`
SELECT id, direction, content_type, source_device_id, source_device_name, destination_device_id,
	title, url, selected_text, note, file_ref, tags_json, status, created_at, updated_at
FROM handoffs WHERE id = ?`, id)
	h, err := scanHandoff(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &h, nil
}

// ListHandoffs lists handoff packages newest-updated first, optionally filtered by status.
func (s *Store) ListHandoffs(status string, limit int) ([]HandoffPackage, error) {
	if limit <= 0 {
		limit = 100
	}
	q := `
SELECT id, direction, content_type, source_device_id, source_device_name, destination_device_id,
	title, url, selected_text, note, file_ref, tags_json, status, created_at, updated_at
FROM handoffs`
	var args []any
	if status != "" && status != "all" {
		q += ` WHERE status = ?`
		args = append(args, status)
	} else {
		q += ` WHERE status != 'dismissed'`
	}
	q += ` ORDER BY updated_at DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []HandoffPackage
	for rows.Next() {
		h, err := scanHandoff(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// UpdateHandoffStatus updates status ("active" | "opened" | "dismissed") cleanly.
func (s *Store) UpdateHandoffStatus(id, status string) error {
	if _, err := s.db.Exec(`UPDATE handoffs SET status = ?, updated_at = ? WHERE id = ?`, status, time.Now().UnixMilli(), id); err != nil {
		return err
	}
	if status == "dismissed" {
		_ = s.deleteFTSEntry(s.db, "handoff:"+id)
	}
	return nil
}

func scanHandoff(s scanner) (HandoffPackage, error) {
	var h HandoffPackage
	var tagsRaw string
	err := s.Scan(
		&h.ID, &h.Direction, &h.ContentType, &h.SourceDeviceID, &h.SourceDeviceName, &h.DestinationDeviceID,
		&h.Title, &h.URL, &h.SelectedText, &h.Note, &h.FileRef, &tagsRaw, &h.Status, &h.CreatedAt, &h.UpdatedAt,
	)
	if err != nil {
		return h, err
	}
	_ = json.Unmarshal([]byte(tagsRaw), &h.Tags)
	if h.Tags == nil {
		h.Tags = []string{}
	}
	return h, nil
}

type sqlExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}

func (s *Store) deleteFTSEntry(ex sqlExecer, docID string) error {
	var rowID int64
	err := ex.QueryRow(`SELECT fts_rowid FROM universal_fts_map WHERE doc_id = ?`, docID).Scan(&rowID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := ex.Exec(`DELETE FROM universal_fts WHERE rowid = ?`, rowID); err != nil {
		return err
	}
	_, err = ex.Exec(`DELETE FROM universal_fts_map WHERE doc_id = ?`, docID)
	return err
}

func (s *Store) upsertFTSEntry(ex sqlExecer, docID, sourceType, kind, deviceID, targetRef string, createdAt int64, title, body, tags, deviceName string) error {
	if err := s.deleteFTSEntry(ex, docID); err != nil {
		return err
	}
	res, err := ex.Exec(`
INSERT INTO universal_fts(doc_id, source_type, kind, device_id, target_ref, created_at, title, body, tags, device_name)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		docID, sourceType, kind, deviceID, targetRef, createdAt, title, body, tags, deviceName,
	)
	if err != nil {
		return err
	}
	rowID, err := res.LastInsertId()
	if err != nil {
		return err
	}
	_, err = ex.Exec(`INSERT OR REPLACE INTO universal_fts_map(doc_id, fts_rowid) VALUES(?, ?)`, docID, rowID)
	return err
}

func (s *Store) syncTransferFTS(tr TransferRecord) {
	names := make([]string, 0, len(tr.Items))
	bodies := make([]string, 0, len(tr.Items))
	targetRef := ""
	for _, it := range tr.Items {
		names = append(names, it.RelPath)
		if it.FinalPath != "" && targetRef == "" {
			targetRef = it.FinalPath
		}
		if it.TextContent != "" {
			bodies = append(bodies, it.TextContent)
		} else {
			bodies = append(bodies, it.RelPath)
		}
	}
	title := fmt.Sprintf("%s %s (%d item)", tr.Direction, tr.PeerName, tr.TotalFiles)
	if len(names) > 0 && names[0] != "" {
		title = names[0]
		if len(names) > 1 {
			title = fmt.Sprintf("%s +%d", names[0], len(names)-1)
		}
	}
	_ = s.upsertFTSEntry(s.db, "transfer:"+tr.ID, "transfer", tr.Kind, tr.PeerDeviceID, targetRef, tr.CreatedAt, title, strings.Join(bodies, "\n"), string(tr.Status), tr.PeerName)
}

// ReindexUniversalFTS rebuilds the FTS5 universal_fts index from persistent SQLite tables.
func (s *Store) ReindexUniversalFTS() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM universal_fts`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM universal_fts_map`); err != nil {
		return err
	}
	if _, err := tx.Exec(`
INSERT INTO universal_fts(doc_id, source_type, kind, device_id, target_ref, created_at, title, body, tags, device_name)
SELECT 'inbox:' || id, 'inbox', kind, source_device_id,
	CASE WHEN body != '' THEN body ELSE local_path END,
	updated_at, title, TRIM(body || char(10) || rel_path || char(10) || local_path), tags_json, source_device_name
FROM inbox_items WHERE deleted_at = 0`); err != nil {
		return err
	}
	if _, err := tx.Exec(`
INSERT INTO universal_fts(doc_id, source_type, kind, device_id, target_ref, created_at, title, body, tags, device_name)
SELECT 'handoff:' || id, 'handoff', content_type, source_device_id,
	CASE WHEN url != '' THEN url ELSE file_ref END,
	updated_at, title, TRIM(url || char(10) || selected_text || char(10) || note || char(10) || file_ref), tags_json, source_device_name
FROM handoffs WHERE status != 'dismissed'`); err != nil {
		return err
	}
	if _, err := tx.Exec(`
INSERT INTO universal_fts(doc_id, source_type, kind, device_id, target_ref, created_at, title, body, tags, device_name)
SELECT 'clipboard:' || id, 'clipboard', content_type, peer_device_id, content, created_at,
	substr(content, 1, 72), content, content_type, peer_name
FROM clipboard_history`); err != nil {
		return err
	}
	if _, err := tx.Exec(`
INSERT INTO universal_fts(doc_id, source_type, kind, device_id, target_ref, created_at, title, body, tags, device_name)
SELECT 'device:' || device_id, 'device', os, device_id, device_id, last_seen_at, name, os || ' ' || last_ip, 'device', name
FROM trusted_devices WHERE revoked = 0`); err != nil {
		return err
	}
	if _, err := tx.Exec(`
INSERT INTO universal_fts(doc_id, source_type, kind, device_id, target_ref, created_at, title, body, tags, device_name)
SELECT 'transfer:' || t.id, 'transfer', t.kind, t.peer_device_id,
	COALESCE((SELECT final_path FROM transfer_items WHERE transfer_id = t.id AND final_path != '' LIMIT 1), ''),
	t.created_at,
	COALESCE((SELECT rel_path FROM transfer_items WHERE transfer_id = t.id LIMIT 1), t.peer_name),
	COALESCE((SELECT group_concat(rel_path || ' ' || text_content, char(10)) FROM transfer_items WHERE transfer_id = t.id), ''),
	t.status, t.peer_name
FROM transfers t`); err != nil {
		return err
	}
	if _, err := tx.Exec(`
INSERT OR REPLACE INTO universal_fts_map(doc_id, fts_rowid)
SELECT doc_id, rowid FROM universal_fts`); err != nil {
		return err
	}
	return tx.Commit()
}

// SearchUniversalFTS queries universal_fts using tokenized FTS5 MATCH (with recent fallback when empty).
func (s *Store) SearchUniversalFTS(q SearchQuery) ([]SearchResult, error) {
	if q.Limit <= 0 {
		q.Limit = 40
	}
	var clauses []string
	var args []any

	ftsExpr := buildFTSMatchQuery(q.Query)
	orderExpr := `created_at DESC`
	scoreSelect := `0.0`
	if ftsExpr != "" {
		clauses = append(clauses, `universal_fts MATCH ?`)
		args = append(args, ftsExpr)
		scoreSelect = `-bm25(universal_fts, 2.5, 1.0, 1.5, 0.8)`
		orderExpr = `bm25(universal_fts, 2.5, 1.0, 1.5, 0.8) ASC, created_at DESC`
	}
	if q.SourceType != "" && q.SourceType != "all" {
		clauses = append(clauses, `source_type = ?`)
		args = append(args, q.SourceType)
	}
	if q.DeviceID != "" {
		clauses = append(clauses, `device_id = ?`)
		args = append(args, q.DeviceID)
	}

	whereSQL := ""
	if len(clauses) > 0 {
		whereSQL = ` WHERE ` + strings.Join(clauses, ` AND `)
	}
	sqlStr := fmt.Sprintf(`
SELECT doc_id, source_type, kind, title, substr(body, 1, 160), device_id, device_name, tags, target_ref, created_at, %s
FROM universal_fts%s ORDER BY %s LIMIT ?`, scoreSelect, whereSQL, orderExpr)
	args = append(args, q.Limit)

	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SearchResult
	for rows.Next() {
		var r SearchResult
		var docID string
		if err := rows.Scan(&docID, &r.SourceType, &r.Kind, &r.Title, &r.Snippet, &r.DeviceID, &r.DeviceName, &r.Tags, &r.TargetRef, &r.CreatedAt, &r.Score); err != nil {
			return nil, err
		}
		if _, idPart, ok := strings.Cut(docID, ":"); ok {
			r.ID = idPart
		} else {
			r.ID = docID
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// buildFTSMatchQuery sanitizes arbitrary user input into safe FTS5 prefix tokens.
func buildFTSMatchQuery(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	tokens := make([]string, 0, len(fields))
	for _, f := range fields {
		cleaned := strings.Map(func(r rune) rune {
			if r == '"' || r == '*' || r == '(' || r == ')' || r == ':' {
				return -1
			}
			return r
		}, f)
		cleaned = strings.TrimSpace(cleaned)
		if cleaned == "" {
			continue
		}
		tokens = append(tokens, `"`+cleaned+`"*`)
	}
	return strings.Join(tokens, " ")
}

func firstLineText(s, fallback string) string {
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			if len(t) > 72 {
				return t[:72] + "..."
			}
			return t
		}
	}
	return fallback
}

// UpsertAutomationRule creates or updates a Trigger -> Condition -> Action rule.
func (s *Store) UpsertAutomationRule(r AutomationRule) error {
	_, err := s.db.Exec(`
INSERT INTO automation_rules(
	id, name, description, enabled, require_confirm, trigger_type,
	cond_device_id, cond_kind, cond_contains, cond_tag,
	action_type, action_param, created_at, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	name = excluded.name,
	description = excluded.description,
	enabled = excluded.enabled,
	require_confirm = excluded.require_confirm,
	trigger_type = excluded.trigger_type,
	cond_device_id = excluded.cond_device_id,
	cond_kind = excluded.cond_kind,
	cond_contains = excluded.cond_contains,
	cond_tag = excluded.cond_tag,
	action_type = excluded.action_type,
	action_param = excluded.action_param,
	updated_at = excluded.updated_at`,
		r.ID, r.Name, r.Description, boolToInt(r.Enabled), boolToInt(r.RequireConfirm), r.TriggerType,
		r.CondDeviceID, r.CondKind, r.CondContains, r.CondTag, r.ActionType, r.ActionParam, r.CreatedAt, r.UpdatedAt,
	)
	return err
}

// ListAutomationRules lists all saved rules ordered by creation time.
func (s *Store) ListAutomationRules() ([]AutomationRule, error) {
	rows, err := s.db.Query(`
SELECT id, name, description, enabled, require_confirm, trigger_type,
	cond_device_id, cond_kind, cond_contains, cond_tag,
	action_type, action_param, created_at, updated_at
FROM automation_rules ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AutomationRule
	for rows.Next() {
		var r AutomationRule
		var en, req int
		if err := rows.Scan(
			&r.ID, &r.Name, &r.Description, &en, &req, &r.TriggerType,
			&r.CondDeviceID, &r.CondKind, &r.CondContains, &r.CondTag,
			&r.ActionType, &r.ActionParam, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		r.Enabled = en != 0
		r.RequireConfirm = req != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// ToggleAutomationRule enables or disables a rule.
func (s *Store) ToggleAutomationRule(id string, enabled bool) error {
	_, err := s.db.Exec(`UPDATE automation_rules SET enabled = ?, updated_at = ? WHERE id = ?`, boolToInt(enabled), time.Now().UnixMilli(), id)
	return err
}

// DeleteAutomationRule deletes a rule by ID.
func (s *Store) DeleteAutomationRule(id string) error {
	_, err := s.db.Exec(`DELETE FROM automation_rules WHERE id = ?`, id)
	return err
}

// RecordAutomationRun stores an execution record and trims to the latest 300 entries.
func (s *Store) RecordAutomationRun(run AutomationRun) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`
INSERT INTO automation_runs(
	id, rule_id, rule_name, trigger_type, target_id, target_ref,
	action_type, action_param, status, summary, error_msg, created_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.RuleID, run.RuleName, run.TriggerType, run.TargetID, run.TargetRef,
		run.ActionType, run.ActionParam, run.Status, run.Summary, run.ErrorMsg, run.CreatedAt,
	); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM automation_runs WHERE id NOT IN (SELECT id FROM automation_runs ORDER BY created_at DESC LIMIT 300)`); err != nil {
		return err
	}
	return tx.Commit()
}

// GetAutomationRun fetches a single run record by ID.
func (s *Store) GetAutomationRun(id string) (*AutomationRun, error) {
	row := s.db.QueryRow(`
SELECT id, rule_id, rule_name, trigger_type, target_id, target_ref,
	action_type, action_param, status, summary, error_msg, created_at
FROM automation_runs WHERE id = ?`, id)
	var r AutomationRun
	err := row.Scan(
		&r.ID, &r.RuleID, &r.RuleName, &r.TriggerType, &r.TargetID, &r.TargetRef,
		&r.ActionType, &r.ActionParam, &r.Status, &r.Summary, &r.ErrorMsg, &r.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// UpdateAutomationRunStatus updates status, summary, and error message on an existing run.
func (s *Store) UpdateAutomationRunStatus(id, status, summary, errMsg string) error {
	_, err := s.db.Exec(`UPDATE automation_runs SET status = ?, summary = ?, error_msg = ? WHERE id = ?`, status, summary, errMsg, id)
	return err
}

// ListAutomationRuns returns recent automation execution records newest-first.
func (s *Store) ListAutomationRuns(limit int) ([]AutomationRun, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`
SELECT id, rule_id, rule_name, trigger_type, target_id, target_ref,
	action_type, action_param, status, summary, error_msg, created_at
FROM automation_runs ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AutomationRun
	for rows.Next() {
		var r AutomationRun
		if err := rows.Scan(
			&r.ID, &r.RuleID, &r.RuleName, &r.TriggerType, &r.TargetID, &r.TargetRef,
			&r.ActionType, &r.ActionParam, &r.Status, &r.Summary, &r.ErrorMsg, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpsertApprovedFolder saves or updates an explicitly approved folder for remote browsing.
func (s *Store) UpsertApprovedFolder(f ApprovedFolder) error {
	allowedJSON, err := json.Marshal(f.AllowedDevices)
	if err != nil {
		allowedJSON = []byte("[]")
	}
	_, err = s.db.Exec(`
INSERT INTO approved_folders (id, name, local_path, read_only, allowed_devices_json, created_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	name = excluded.name,
	local_path = excluded.local_path,
	read_only = excluded.read_only,
	allowed_devices_json = excluded.allowed_devices_json`,
		f.ID, f.Name, f.LocalPath, boolToInt(f.ReadOnly), string(allowedJSON), f.CreatedAt,
	)
	return err
}

// GetApprovedFolder fetches a single approved folder by ID.
func (s *Store) GetApprovedFolder(id string) (*ApprovedFolder, error) {
	var f ApprovedFolder
	var ro int
	var allowedRaw string
	err := s.db.QueryRow(`
SELECT id, name, local_path, read_only, allowed_devices_json, created_at
FROM approved_folders WHERE id = ?`, id).Scan(
		&f.ID, &f.Name, &f.LocalPath, &ro, &allowedRaw, &f.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f.ReadOnly = ro != 0
	_ = json.Unmarshal([]byte(allowedRaw), &f.AllowedDevices)
	if f.AllowedDevices == nil {
		f.AllowedDevices = []string{}
	}
	return &f, nil
}

// ListApprovedFolders lists all explicitly approved folders ordered by creation time.
func (s *Store) ListApprovedFolders() ([]ApprovedFolder, error) {
	rows, err := s.db.Query(`
SELECT id, name, local_path, read_only, allowed_devices_json, created_at
FROM approved_folders ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ApprovedFolder
	for rows.Next() {
		var f ApprovedFolder
		var ro int
		var allowedRaw string
		if err := rows.Scan(&f.ID, &f.Name, &f.LocalPath, &ro, &allowedRaw, &f.CreatedAt); err != nil {
			return nil, err
		}
		f.ReadOnly = ro != 0
		_ = json.Unmarshal([]byte(allowedRaw), &f.AllowedDevices)
		if f.AllowedDevices == nil {
			f.AllowedDevices = []string{}
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// DeleteApprovedFolder revokes remote browsing access to an approved folder.
func (s *Store) DeleteApprovedFolder(id string) error {
	_, err := s.db.Exec(`DELETE FROM approved_folders WHERE id = ?`, id)
	return err
}
