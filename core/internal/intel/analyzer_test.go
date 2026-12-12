package intel

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAnalyzeTextEntitiesAndTags(t *testing.T) {
	body := "Please review the invoice at https://bridge.local/billing by 2026-12-20.\nContact alice@example.com or +1 555-234-5678."
	res := AnalyzeText("Vendor Invoice", body, "note")

	if !slices.Contains(res.URLs, "https://bridge.local/billing") {
		t.Fatalf("expected URL extracted, got %+v", res.URLs)
	}
	if !slices.Contains(res.Emails, "alice@example.com") {
		t.Fatalf("expected email extracted, got %+v", res.Emails)
	}
	if !slices.Contains(res.Phones, "+1 555-234-5678") {
		t.Fatalf("expected phone extracted, got %+v", res.Phones)
	}
	if !slices.Contains(res.Dates, "2026-12-20") {
		t.Fatalf("expected date extracted, got %+v", res.Dates)
	}
	if !slices.Contains(res.SuggestedTags, "finance") || !slices.Contains(res.SuggestedTags, "contact") {
		t.Fatalf("expected suggested tags finance/contact, got %+v", res.SuggestedTags)
	}
}

func TestExtractTextFromFileSafeAndBinaryReject(t *testing.T) {
	dir := t.TempDir()
	mdFile := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(mdFile, []byte("# Meeting Notes\nAction item: finalize protocol"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := ExtractTextFromFile(mdFile)
	if got == "" || got != "# Meeting Notes\nAction item: finalize protocol" {
		t.Fatalf("unexpected extracted markdown: %q", got)
	}

	binFile := filepath.Join(dir, "blob.bin")
	if err := os.WriteFile(binFile, []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}
	if b := ExtractTextFromFile(binFile); b != "" {
		t.Fatalf("expected binary file extraction empty, got %q", b)
	}
}
