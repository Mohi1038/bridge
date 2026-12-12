package inbox

import (
	"slices"
	"strings"
	"testing"

	"github.com/bridge-connect/bridge/core/internal/storage"
)

// A scanned PDF carries its on-device OCR text as the manifest textContent; the
// receiver must index that text (PDF bytes themselves are not text-extractable).
func TestIngestTransferIndexesSenderOCRText(t *testing.T) {
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := NewService(store)

	ocr := "INVOICE #4821\nTotal due: 1,250.00\nContact billing@example.com\x00\x07"
	tr := &storage.TransferRecord{
		ID:           "tr-scan-1",
		Direction:    "receive",
		Kind:         "file",
		PeerDeviceID: "dev-phone",
		PeerName:     "Samsung Galaxy",
		Status:       storage.StatusCompleted,
		Items: []storage.TransferItem{{
			ItemIndex:    0,
			RelPath:      "Scan 2026-12-12 16.52.01.pdf",
			SizeBytes:    48213,
			SHA256Actual: "deadbeef",
			FinalPath:    "/tmp/Downloads/Bridge/Scan 2026-12-12 16.52.01.pdf",
			MimeType:     "application/pdf",
			TextContent:  ocr,
			Status:       "completed",
		}},
	}
	got, err := svc.IngestTransfer(tr, map[int]string{0: "application/pdf"})
	if err != nil || len(got) != 1 {
		t.Fatalf("IngestTransfer: err=%v len=%d", err, len(got))
	}
	it := got[0]
	if it.Kind != "document" {
		t.Fatalf("kind = %q, want document", it.Kind)
	}
	if !strings.Contains(it.Body, "INVOICE #4821") || !strings.Contains(it.Body, "billing@example.com") {
		t.Fatalf("OCR text not indexed in body: %q", it.Body)
	}
	if strings.ContainsAny(it.Body, "\x00\x07") {
		t.Fatalf("control bytes were not stripped: %q", it.Body)
	}
	if !slices.Contains(it.Tags, "scanned") {
		t.Fatalf("expected scanned tag, got %v", it.Tags)
	}
}
