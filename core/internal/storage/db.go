package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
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
	AutoAcceptTrusted   bool           `json:"autoAcceptTrusted"`
	ClipboardSync       bool           `json:"clipboardSync"`
	QuietMode           bool           `json:"quietMode"`
	LaunchAtStartup     bool           `json:"launchAtStartup"`
	ExcludedClipboardApps []string     `json:"excludedClipboardApps"`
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
	return err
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
	_, err := s.db.Exec(`UPDATE trusted_devices SET revoked = 1, auto_accept = 0, allow_clipboard = 0 WHERE device_id = ?`, deviceID)
	return err
}

// DeleteDevice permanently removes a device record.
func (s *Store) DeleteDevice(deviceID string) error {
	_, err := s.db.Exec(`DELETE FROM trusted_devices WHERE device_id = ?`, deviceID)
	return err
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
	return tx.Commit()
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
