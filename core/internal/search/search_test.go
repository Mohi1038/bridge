package search

import (
	"fmt"
	"testing"
	"time"

	"github.com/bridge-connect/bridge/core/internal/inbox"
	"github.com/bridge-connect/bridge/core/internal/storage"
)

func TestUniversalSearchFTSSyncAnd10kLatency(t *testing.T) {
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	inboxSvc := inbox.NewService(store)
	searchSvc := NewService(store)

	note, err := inboxSvc.CreateNote("Q4 Architecture Brief", "Zero-knowledge LAN mTLS design with SHA-256 verification", []string{"security", "spec"}, "mac-1", "MacBook")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertHandoff(storage.HandoffPackage{
		ID:               "hoff-search-1",
		Direction:        "receive",
		ContentType:      "url",
		SourceDeviceID:   "phone-1",
		SourceDeviceName: "Pixel",
		Title:            "Bridge Handoff Article",
		URL:              "https://bridge.local/handoff-guide",
		Status:           "active",
		CreatedAt:        time.Now().UnixMilli(),
		UpdatedAt:        time.Now().UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}

	hits, err := searchSvc.Search(storage.SearchQuery{Query: "zero-knowledge mTLS"})
	if err != nil || len(hits) != 1 || hits[0].SourceType != "inbox" || hits[0].ID != note.ID {
		t.Fatalf("unexpected inbox search hits: %+v err=%v", hits, err)
	}

	// Punctuation / special chars should never crash FTS5 MATCH.
	if _, err := searchSvc.Search(storage.SearchQuery{Query: `https://bridge.local/handoff-guide "test":*(bar)`}); err != nil {
		t.Fatalf("punctuation query failed: %v", err)
	}

	// Soft deleting the inbox item immediately removes it from Universal Search.
	if err := inboxSvc.Trash(note.ID); err != nil {
		t.Fatal(err)
	}
	afterTrash, _ := searchSvc.Search(storage.SearchQuery{Query: "zero-knowledge"})
	if len(afterTrash) != 0 {
		t.Fatalf("expected trashed item removed from FTS index, got %+v", afterTrash)
	}

	// Benchmark 10,000 indexed entries query latency (< 50ms requirement).
	now := time.Now().UnixMilli()
	for i := 0; i < 10000; i++ {
		if err := store.UpsertInboxItem(storage.InboxItem{
			ID:               fmt.Sprintf("bench-%d", i),
			Kind:             "note",
			Title:            fmt.Sprintf("Benchmark Document %d", i),
			Body:             fmt.Sprintf("Local-first distributed synchronization payload number %d", i),
			SourceDeviceName: "MacBook",
			Tags:             []string{"bench"},
			CreatedAt:        now,
			UpdatedAt:        now + int64(i),
		}); err != nil {
			t.Fatal(err)
		}
	}

	start := time.Now()
	benchHits, err := searchSvc.Search(storage.SearchQuery{Query: "synchronization 9876", Limit: 20})
	elapsed := time.Since(start)
	if err != nil || len(benchHits) == 0 {
		t.Fatalf("10k benchmark search failed: err=%v hits=%d", err, len(benchHits))
	}
	if elapsed >= max10kSearchLatency {
		t.Fatalf("expected 10k FTS5 search < %v, took %v", max10kSearchLatency, elapsed)
	}
	t.Logf("10k FTS5 query completed in %v", elapsed)

	// Verify updating an existing item replaces its FTS entry without duplicates.
	updatedItem := storage.InboxItem{
		ID:               "bench-9876",
		Kind:             "note",
		Title:            "Updated Benchmark Document 9876",
		Body:             "Uniquereplacedtoken9876 payload",
		SourceDeviceName: "MacBook",
		Tags:             []string{"bench"},
		CreatedAt:        now,
		UpdatedAt:        now + 20000,
	}
	if err := store.UpsertInboxItem(updatedItem); err != nil {
		t.Fatal(err)
	}
	replacedHits, err := searchSvc.Search(storage.SearchQuery{Query: "Uniquereplacedtoken9876", Limit: 10})
	if err != nil || len(replacedHits) != 1 || replacedHits[0].ID != "bench-9876" {
		t.Fatalf("expected exactly 1 hit for updated item, got %+v err=%v", replacedHits, err)
	}
	oldHits, _ := searchSvc.Search(storage.SearchQuery{Query: "synchronization 9876", Limit: 10})
	if len(oldHits) != 0 {
		t.Fatalf("expected old FTS entry removed on update, got %+v", oldHits)
	}

	// Verify ReindexUniversalFTS keeps the rowid map in sync for subsequent deletes.
	if err := store.ReindexUniversalFTS(); err != nil {
		t.Fatal(err)
	}
	if err := inboxSvc.Trash("bench-9876"); err != nil {
		t.Fatal(err)
	}
	afterReindexTrash, _ := searchSvc.Search(storage.SearchQuery{Query: "Uniquereplacedtoken9876", Limit: 10})
	if len(afterReindexTrash) != 0 {
		t.Fatalf("expected trashed item removed after reindex, got %+v", afterReindexTrash)
	}
}
