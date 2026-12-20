package transfer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bridge-connect/bridge/core/internal/storage"
)

func TestValidateTransferID(t *testing.T) {
	good := []string{
		"12345678",
		"550e8400-e29b-41d4-a716-446655440000",
		"transfer_ABC-123456",
		strings.Repeat("a", 64),
	}
	for _, id := range good {
		if err := ValidateTransferID(id); err != nil {
			t.Fatalf("expected transfer ID %q to be valid, got %v", id, err)
		}
	}
	bad := []string{
		"",
		"short",
		"..",
		"../escape123",
		"../../etc/passwd",
		"abc/def12345",
		"abc\\def12345",
		"abc def 12345",
		"abc\x00def12345",
		"abc..def12345",
		strings.Repeat("a", 65),
	}
	for _, id := range bad {
		if err := ValidateTransferID(id); err == nil {
			t.Fatalf("expected transfer ID %q to be rejected", id)
		}
	}
}

func TestSanitizeRelativePathRejectsAttacks(t *testing.T) {
	badPaths := []string{
		"",
		"/etc/passwd",
		"\\Windows\\System32\\cmd.exe",
		"C:\\Users\\test\\evil.exe",
		"../secret.txt",
		"foo/../../bar.txt",
		"folder/CON.txt",
		"null\x00byte.txt",
		".",
		"./",
	}
	for _, p := range badPaths {
		if got, err := SanitizeRelativePath(p); err == nil {
			t.Fatalf("expected path %q to be rejected, but got %q", p, got)
		}
	}

	good, err := SanitizeRelativePath("photos/2026/holiday.jpg")
	if err != nil {
		t.Fatalf("expected valid path to pass, got %v", err)
	}
	if good != filepath.Join("photos", "2026", "holiday.jpg") {
		t.Fatalf("unexpected sanitized path %q", good)
	}
}

func TestResolveSafeDestinationBlocksSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	escapeLink := filepath.Join(root, "escape")
	if err := os.Symlink(outside, escapeLink); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if _, err := ResolveSafeDestination(root, "escape/pwned.txt"); err == nil {
		t.Fatalf("expected symlink escape to be blocked")
	}
}

func TestPromoteStagedFileConflictPolicies(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "report.txt")
	if err := os.WriteFile(target, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}

	writeStaged := func(content string) (string, string) {
		staged := filepath.Join(root, "staged.bridgepart")
		if err := os.WriteFile(staged, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		h, err := FileSHA256(staged)
		if err != nil {
			t.Fatal(err)
		}
		return staged, h
	}

	// Integrity mismatch must fail
	staged, _ := writeStaged("new content")
	if _, err := PromoteStagedFile(staged, target, strings.Repeat("0", 64), storage.ConflictRename); err == nil {
		t.Fatalf("expected sha256 mismatch error")
	}
	_ = os.Remove(staged)

	// Skip policy
	staged, h := writeStaged("new content")
	res, err := PromoteStagedFile(staged, target, h, storage.ConflictSkip)
	if err != nil || res.Status != "skipped" {
		t.Fatalf("expected skip, got %+v err=%v", res, err)
	}
	raw, _ := os.ReadFile(target)
	if string(raw) != "original" {
		t.Fatalf("skip modified original file")
	}

	// Rename policy
	staged, h = writeStaged("renamed content")
	res, err = PromoteStagedFile(staged, target, h, storage.ConflictRename)
	if err != nil || res.Status != "completed" {
		t.Fatalf("expected rename completion, got %+v err=%v", res, err)
	}
	if res.FinalPath != filepath.Join(root, "report (1).txt") {
		t.Fatalf("unexpected rename target %q", res.FinalPath)
	}

	// Replace policy
	staged, h = writeStaged("replaced content")
	res, err = PromoteStagedFile(staged, target, h, storage.ConflictReplace)
	if err != nil || res.FinalPath != target {
		t.Fatalf("expected replace at %q, got %+v err=%v", target, res, err)
	}
	raw, _ = os.ReadFile(target)
	if string(raw) != "replaced content" {
		t.Fatalf("replace did not overwrite target")
	}
}
