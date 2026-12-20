package handoff

import (
	"testing"

	"github.com/bridge-connect/bridge/core/internal/inbox"
	"github.com/bridge-connect/bridge/core/internal/storage"
)

func TestURLSchemeAllowlistBlocksUnsafeSchemes(t *testing.T) {
	valid := []string{"", "https://example.com/docs", "http://localhost:8080/path?x=1"}
	for _, raw := range valid {
		if _, err := ValidateHTTPURL(raw); err != nil {
			t.Fatalf("expected valid URL %q, got %v", raw, err)
		}
	}

	unsafe := []string{
		"javascript:alert(1)",
		"JAVASCRIPT:void(0)",
		"file:///etc/passwd",
		"data:text/html,<script>alert(1)</script>",
		"vbscript:msgbox(1)",
		"https:///missing-host",
	}
	for _, raw := range unsafe {
		if _, err := ValidateHTTPURL(raw); err == nil {
			t.Fatalf("expected unsafe URL %q to be rejected", raw)
		}
	}
}

func TestHandoffLifecycleAndSaveToInbox(t *testing.T) {
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	inboxSvc := inbox.NewService(store)
	svc := NewService(store, inboxSvc)

	pkg, err := svc.PrepareOutbound("mac-1", "MacBook", "phone-1", "url", "Go Spec", "https://go.dev/doc/", "Spec excerpt", "Read section 4", "", []string{"Go", "Docs"})
	if err != nil {
		t.Fatalf("PrepareOutbound: %v", err)
	}

	// Simulate incoming package on receiver with rejected javascript URI check.
	if _, err := svc.AcceptIncoming(storage.HandoffPackage{
		SourceDeviceID: "evil",
		Title:          "Bad link",
		URL:            "javascript:alert(1)",
	}); err == nil {
		t.Fatalf("expected AcceptIncoming to reject javascript: URL")
	}

	rxPkg, err := svc.AcceptIncoming(storage.HandoffPackage{
		ID:               "rx-hoff-1",
		ContentType:      "url",
		SourceDeviceID:   "phone-1",
		SourceDeviceName: "Android",
		Title:            "Bridge Design Notes",
		URL:              "https://bridge.local/notes",
		SelectedText:     "Local-first architecture",
		Note:             "Check search pipeline",
		Tags:             []string{"#arch"},
	})
	if err != nil {
		t.Fatalf("AcceptIncoming: %v", err)
	}
	if rxPkg.Direction != "receive" || rxPkg.Status != "active" {
		t.Fatalf("unexpected incoming handoff: %+v", rxPkg)
	}

	savedInbox, err := svc.SaveToInbox(rxPkg.ID)
	if err != nil || savedInbox.Title != "Bridge Design Notes" {
		t.Fatalf("SaveToInbox failed: item=%+v err=%v", savedInbox, err)
	}
	opened, err := svc.MarkOpened(rxPkg.ID)
	if err != nil || opened.Status != "opened" {
		t.Fatalf("MarkOpened failed: %+v err=%v", opened, err)
	}
	if err := svc.Dismiss(pkg.ID); err != nil {
		t.Fatal(err)
	}
	active, _ := svc.List("all", 20)
	if len(active) != 1 || active[0].ID != rxPkg.ID {
		t.Fatalf("expected 1 remaining non-dismissed handoff, got %+v", active)
	}

	// Peer-provided FileRef must be a safe relative path (reject absolute, UNC, drive, traversal).
	badRefs := []string{
		"/etc/passwd",
		`\\evil.local\share\payload.txt`,
		`C:\Windows\win.ini`,
		"../../secret.txt",
	}
	for _, ref := range badRefs {
		if _, err := svc.AcceptIncoming(storage.HandoffPackage{
			SourceDeviceID: "evil",
			Title:          "Bad ref",
			FileRef:        ref,
		}); err == nil {
			t.Fatalf("expected AcceptIncoming to reject unsafe fileRef %q", ref)
		}
	}
	safeRefPkg, err := svc.AcceptIncoming(storage.HandoffPackage{
		ID:             "rx-hoff-safe-ref",
		SourceDeviceID: "phone-1",
		Title:          "Safe ref",
		FileRef:        "docs/report.pdf",
	})
	if err != nil || safeRefPkg.FileRef != "docs/report.pdf" {
		t.Fatalf("expected safe relative fileRef accepted, got %+v err=%v", safeRefPkg, err)
	}
}
