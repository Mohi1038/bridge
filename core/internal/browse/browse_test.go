package browse

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bridge-connect/bridge/core/internal/storage"
)

func TestApprovedFolderContainmentAllowlistAndSymlinkBlock(t *testing.T) {
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	svc := NewService(store)

	sharedDir := t.TempDir()
	outsideDir := t.TempDir()
	outsideSecret := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideSecret, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	subDir := filepath.Join(sharedDir, "reports")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(subDir, "q4.pdf")
	if err := os.WriteFile(reportPath, []byte("PDF-DATA"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Create a symlink inside sharedDir pointing outside to outsideSecret.
	_ = os.Symlink(outsideSecret, filepath.Join(sharedDir, "escape.txt"))

	folder, err := svc.AddFolder("Work Reports", sharedDir, []string{"device-phone"})
	if err != nil {
		t.Fatalf("AddFolder: %v", err)
	}

	// Unauthorized device sees zero roots and cannot list or pull.
	rootsOther, err := svc.RootsForPeer("device-stranger")
	if err != nil || len(rootsOther) != 0 {
		t.Fatalf("expected 0 roots for unauthorized peer, got %+v err=%v", rootsOther, err)
	}
	if _, err := svc.ListDirectory("device-stranger", folder.ID, ""); err == nil {
		t.Fatal("expected unauthorized peer ListDirectory to fail")
	}

	// Authorized device lists directory and does NOT see the symlink escape.txt.
	listing, err := svc.ListDirectory("device-phone", folder.ID, "")
	if err != nil {
		t.Fatalf("ListDirectory root: %v", err)
	}
	if len(listing.Entries) != 1 || listing.Entries[0].Name != "reports" || !listing.Entries[0].IsDir {
		t.Fatalf("unexpected root listing (symlink must be omitted): %+v", listing.Entries)
	}

	// Path traversal and direct symlink pull must both fail.
	if _, _, _, err := svc.ResolveFileForPull("device-phone", folder.ID, "../secret.txt"); err == nil {
		t.Fatal("expected ../ traversal to be rejected")
	}
	if _, _, _, err := svc.ResolveFileForPull("device-phone", folder.ID, "escape.txt"); err == nil {
		t.Fatal("expected symlink escape pull to be rejected")
	}

	// Legitimate nested file pull succeeds.
	canon, name, size, err := svc.ResolveFileForPull("device-phone", folder.ID, "reports/q4.pdf")
	if err != nil || name != "q4.pdf" || size != 8 || canon == "" {
		t.Fatalf("ResolveFileForPull failed: canon=%q name=%q size=%d err=%v", canon, name, size, err)
	}

	// Revoking folder immediately blocks access.
	if err := svc.RemoveFolder(folder.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListDirectory("device-phone", folder.ID, ""); err == nil {
		t.Fatal("expected revoked folder to deny access")
	}
}
