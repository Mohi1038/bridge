package automate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bridge-connect/bridge/core/internal/handoff"
	"github.com/bridge-connect/bridge/core/internal/inbox"
	"github.com/bridge-connect/bridge/core/internal/storage"
)

func TestAutomationTriggerConditionActionAndLoopSafety(t *testing.T) {
	dir := t.TempDir()
	dlDir := filepath.Join(dir, "downloads")
	_ = os.MkdirAll(dlDir, 0o755)

	store, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	inboxSvc := inbox.NewService(store)
	handoffSvc := handoff.NewService(store, inboxSvc)
	var events []string
	svc := NewService(store, inboxSvc, handoffSvc, func() storage.Settings {
		return storage.Settings{DownloadDir: dlDir}
	}, func(evType string, _ any) {
		events = append(events, evType)
	})

	// Reject arbitrary/disallowed action types or unsafe path traversal subfolders.
	if _, err := svc.SaveRule(storage.AutomationRule{
		Name:        "Evil Shell",
		TriggerType: "inbox_added",
		ActionType:  "exec_shell",
		ActionParam: "rm -rf /",
	}); err == nil {
		t.Fatalf("expected unsupported action type to be rejected")
	}
	if _, err := svc.SaveRule(storage.AutomationRule{
		Name:        "Traversal Move",
		TriggerType: "transfer_completed",
		ActionType:  "move_to_subfolder",
		ActionParam: "../../etc",
	}); err == nil {
		t.Fatalf("expected path traversal subfolder to be rejected")
	}

	// Rule 1: auto-tag received URL items in Inbox as #reading.
	tagRule, err := svc.SaveRule(storage.AutomationRule{
		Name:        "Tag Reading URLs",
		Enabled:     true,
		TriggerType: "inbox_added",
		CondKind:    "url",
		ActionType:  "add_tag",
		ActionParam: "reading",
	})
	if err != nil {
		t.Fatal(err)
	}

	note, err := inboxSvc.CreateNote("Article", "https://bridge.local/spec", nil, "dev-1", "Phone")
	if err != nil {
		t.Fatal(err)
	}
	// Trigger as if arrived as a URL item.
	note.Kind = "url"
	_ = store.UpsertInboxItem(note)
	svc.HandleInboxAdded(note)
	svc.HandleInboxAdded(note) // Second call on same ID must be skipped by loop guard!

	updated, _ := inboxSvc.Get(note.ID)
	if len(updated.Tags) != 1 || updated.Tags[0] != "reading" {
		t.Fatalf("expected tag #reading applied once, got %+v", updated.Tags)
	}
	runs, _ := svc.ListRuns(20)
	if len(runs) != 1 || runs[0].RuleID != tagRule.ID || runs[0].Status != "success" {
		t.Fatalf("expected exactly 1 success run (no loop), got %+v", runs)
	}

	// Rule 2: move screenshot files safely into Downloads/Bridge/Screenshots.
	if _, err := svc.SaveRule(storage.AutomationRule{
		Name:         "Move Screenshots",
		Enabled:      true,
		TriggerType:  "transfer_completed",
		CondContains: "screenshot",
		ActionType:   "move_to_subfolder",
		ActionParam:  "Screenshots",
	}); err != nil {
		t.Fatal(err)
	}
	shotPath := filepath.Join(dlDir, "screenshot_123.png")
	if err := os.WriteFile(shotPath, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc.HandleTransferCompleted(storage.TransferRecord{
		Direction: "receive",
		Status:    storage.StatusCompleted,
		Items: []storage.TransferItem{
			{ID: "it-shot", RelPath: "screenshot_123.png", FinalPath: shotPath, Status: "completed"},
		},
	})
	if _, err := os.Stat(filepath.Join(dlDir, "Screenshots", "screenshot_123.png")); err != nil {
		t.Fatalf("expected screenshot moved to subfolder: %v", err)
	}

	// Rule 3: requireConfirm gates open_url on handoff_received until user approves.
	if _, err := svc.SaveRule(storage.AutomationRule{
		Name:           "Confirm Handoff URL",
		Enabled:        true,
		RequireConfirm: true,
		TriggerType:    "handoff_received",
		CondKind:       "url",
		ActionType:     "open_url",
	}); err != nil {
		t.Fatal(err)
	}
	svc.HandleHandoffReceived(storage.HandoffPackage{
		ID:          "hoff-auto-1",
		ContentType: "url",
		Title:       "Docs",
		URL:         "https://go.dev/doc/",
	})
	runs, _ = svc.ListRuns(10)
	if runs[0].Status != "pending_confirm" {
		t.Fatalf("expected pending_confirm run, got %+v", runs[0])
	}
	approved, err := svc.RespondRun(runs[0].ID, true)
	if err != nil || approved.Status != "success" {
		t.Fatalf("expected RespondRun approval success, got %+v err=%v", approved, err)
	}

	// Rule 4: move_to_subfolder must refuse moving source files outside DownloadDir.
	outsideFile := filepath.Join(dir, "outside-secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveRule(storage.AutomationRule{
		Name:        "Move Handoff File",
		Enabled:     true,
		TriggerType: "handoff_received",
		ActionType:  "move_to_subfolder",
		ActionParam: "HandoffFiles",
	}); err != nil {
		t.Fatal(err)
	}
	svc.HandleHandoffReceived(storage.HandoffPackage{
		ID:          "hoff-outside-1",
		ContentType: "document",
		Title:       "Escape attempt",
		FileRef:     outsideFile,
	})
	if _, err := os.Stat(outsideFile); err != nil {
		t.Fatalf("expected outside file to remain untouched, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dlDir, "HandoffFiles", "outside-secret.txt")); err == nil {
		t.Fatalf("expected outside file NOT to be moved into DownloadDir")
	}
	runs, _ = svc.ListRuns(1)
	if len(runs) == 0 || runs[0].Status != "failed" {
		t.Fatalf("expected outside move run to fail, got %+v", runs)
	}
}
