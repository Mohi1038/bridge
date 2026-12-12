package inbox

import (
	"testing"
	"time"

	"github.com/bridge-connect/bridge/core/internal/storage"
)

func TestInboxIngestionDedupPinArchiveTrashRetention(t *testing.T) {
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	svc := NewService(store)

	// Ingest completed transfer with an image and a URL text item.
	tr := &storage.TransferRecord{
		ID:           "tr-inbox-1",
		Direction:    "receive",
		Kind:         "file",
		PeerDeviceID: "dev-phone",
		PeerName:     "Samsung Galaxy",
		Status:       storage.StatusCompleted,
		Items: []storage.TransferItem{
			{
				ItemIndex:    0,
				RelPath:      "screenshots/shot.png",
				SizeBytes:    2048,
				SHA256Actual: "abc123",
				FinalPath:    "/tmp/Downloads/Bridge/screenshots/shot.png",
				Status:       "completed",
			},
		},
	}
	ingested, err := svc.IngestTransfer(tr, nil)
	if err != nil || len(ingested) != 1 {
		t.Fatalf("IngestTransfer: err=%v len=%d", err, len(ingested))
	}
	if ingested[0].Kind != "image" || ingested[0].Title != "shot.png" {
		t.Fatalf("unexpected ingested item: %+v", ingested[0])
	}

	// Sending identical SHA-256 again deduplicates instead of creating a duplicate row.
	tr2 := *tr
	tr2.ID = "tr-inbox-2"
	ingested2, err := svc.IngestTransfer(&tr2, nil)
	if err != nil || len(ingested2) != 1 || ingested2[0].ID != ingested[0].ID {
		t.Fatalf("expected deduplication onto existing inbox ID %s, got %+v err=%v", ingested[0].ID, ingested2, err)
	}

	// Create local note + normalize tags.
	note, err := svc.CreateNote("Design Review", "Verify Bridge Inbox layout", []string{"#Design", "design", "  v2 "}, "dev-mac", "MacBook")
	if err != nil {
		t.Fatal(err)
	}
	if len(note.Tags) != 2 || note.Tags[0] != "design" || note.Tags[1] != "v2" {
		t.Fatalf("unexpected normalized tags: %+v", note.Tags)
	}

	// Pinning puts note first, query and tag filters work.
	if err := svc.SetPinned(note.ID, true); err != nil {
		t.Fatal(err)
	}
	pinnedList, err := svc.List(storage.InboxFilter{View: "pinned", Tag: "design"})
	if err != nil || len(pinnedList) != 1 || pinnedList[0].ID != note.ID {
		t.Fatalf("unexpected pinned tag filter result: %+v err=%v", pinnedList, err)
	}

	// Archive, then Trash, Restore, and Purge expired Trash.
	if err := svc.SetArchived(ingested[0].ID, true); err != nil {
		t.Fatal(err)
	}
	arch, _ := svc.List(storage.InboxFilter{View: "archived"})
	if len(arch) != 1 || arch[0].ID != ingested[0].ID {
		t.Fatalf("expected item in archive, got %+v", arch)
	}

	if err := svc.Trash(ingested[0].ID); err != nil {
		t.Fatal(err)
	}
	trashList, _ := svc.List(storage.InboxFilter{View: "trash"})
	if len(trashList) != 1 {
		t.Fatalf("expected 1 trashed item, got %d", len(trashList))
	}

	if err := svc.Restore(ingested[0].ID); err != nil {
		t.Fatal(err)
	}
	active, _ := svc.List(storage.InboxFilter{View: "all"})
	if len(active) != 2 {
		t.Fatalf("expected 2 active items after restore, got %d", len(active))
	}

	// Purge expired items.
	if err := svc.Trash(note.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	purged, err := svc.PurgeExpiredTrash(5 * time.Millisecond)
	if err != nil || purged != 1 {
		t.Fatalf("expected 1 purged expired item, got %d err=%v", purged, err)
	}
}
