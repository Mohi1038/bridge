package storage

import (
	"testing"
	"time"
)

func TestStoreMigrationsChunkBitmapRecoveryAndAudit(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("Open store: %v", err)
	}
	defer s.Close()

	now := time.Now().UnixMilli()
	tr := TransferRecord{
		ID:             "tr-1",
		Direction:      "receive",
		Kind:           "file",
		PeerDeviceID:   "peer-1",
		PeerName:       "Phone",
		Status:         StatusInProgress,
		ConflictPolicy: ConflictRename,
		TotalBytes:     1024,
		TotalFiles:     1,
		CreatedAt:      now,
		UpdatedAt:      now,
		Items: []TransferItem{
			{
				ID:             "item-1",
				TransferID:     "tr-1",
				ItemIndex:      0,
				RelPath:        "test.bin",
				SizeBytes:      1024,
				SHA256Expected: "abc",
				ChunkSize:      512,
				TotalChunks:    2,
				ChunkBitmap:    make([]byte, 1),
				Status:         "pending",
			},
		},
	}
	if err := s.CreateTransfer(tr); err != nil {
		t.Fatalf("CreateTransfer: %v", err)
	}

	dup, recCount, err := s.MarkChunkReceived("tr-1", 0, 0, 512)
	if err != nil || dup || recCount != 1 {
		t.Fatalf("MarkChunkReceived(0): dup=%v rec=%d err=%v", dup, recCount, err)
	}
	// Duplicate chunk mark must be idempotent.
	dup, recCount, err = s.MarkChunkReceived("tr-1", 0, 0, 512)
	if err != nil || !dup || recCount != 1 {
		t.Fatalf("duplicate MarkChunkReceived(0): dup=%v rec=%d err=%v", dup, recCount, err)
	}

	recovered, err := s.RecoverInterruptedTransfers()
	if err != nil || recovered != 1 {
		t.Fatalf("RecoverInterruptedTransfers: recovered=%d err=%v", recovered, err)
	}
	loaded, err := s.GetTransfer("tr-1")
	if err != nil || loaded.Status != StatusPaused || loaded.TransferredBytes != 512 {
		t.Fatalf("unexpected recovered transfer: %+v err=%v", loaded, err)
	}

	if err := s.RecordAuditLog("pair_approved", "peer-1", "Paired with Phone", "info"); err != nil {
		t.Fatalf("RecordAuditLog: %v", err)
	}
	logs, err := s.ListAuditLogs(10)
	if err != nil || len(logs) != 1 || logs[0].EventType != "pair_approved" {
		t.Fatalf("unexpected audit logs: %+v err=%v", logs, err)
	}

	var maxVer int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&maxVer); err != nil || maxVer < 3 {
		t.Fatalf("expected schema migration >= 3, got %d err=%v", maxVer, err)
	}
}
