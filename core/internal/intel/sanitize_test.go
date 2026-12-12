package intel

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSanitizeIndexTextBoundsAndCleans(t *testing.T) {
	if got := SanitizeIndexText("  hello\x00\x1b world\n\tok\x7f  "); got != "hello world\n\tok" {
		t.Fatalf("unexpected sanitised text: %q", got)
	}
	if got := SanitizeIndexText("bad\xffutf8"); got != "badutf8" {
		t.Fatalf("invalid UTF-8 not dropped: %q", got)
	}

	// Multi-byte runes near the cap must never be split.
	huge := strings.Repeat("é", MaxExtractedBytes) // 2 bytes each => 2x the cap
	got := SanitizeIndexText(huge)
	if len(got) > MaxExtractedBytes {
		t.Fatalf("len = %d exceeds cap %d", len(got), MaxExtractedBytes)
	}
	if !utf8.ValidString(got) {
		t.Fatal("truncation produced invalid UTF-8")
	}
}
