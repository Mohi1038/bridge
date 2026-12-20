package automate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bridge-connect/bridge/core/internal/handoff"
	"github.com/bridge-connect/bridge/core/internal/inbox"
	"github.com/bridge-connect/bridge/core/internal/storage"
	"github.com/bridge-connect/bridge/core/internal/transfer"
	"github.com/google/uuid"
)

var allowedActions = map[string]bool{
	"add_tag":           true,
	"pin_inbox":         true,
	"move_to_subfolder": true,
	"save_to_inbox":     true,
	"open_url":          true,
}

var allowedTriggers = map[string]bool{
	"inbox_added":        true,
	"transfer_completed": true,
	"handoff_received":   true,
	"clipboard_received": true,
}

// EventSink emits automation notifications/actions back to the Engine/UI layer.
type EventSink func(eventType string, payload any)

// Service evaluates Trigger -> Condition -> Action automation rules safely without command execution.
type Service struct {
	mu          sync.Mutex
	store       *storage.Store
	inbox       *inbox.Service
	handoff     *handoff.Service
	getSettings func() storage.Settings
	emit        EventSink
	seenKeys    map[string]int64
}

// NewService constructs a Bridge Automation service.
func NewService(
	store *storage.Store,
	inboxSvc *inbox.Service,
	handoffSvc *handoff.Service,
	getSettings func() storage.Settings,
	emit EventSink,
) *Service {
	return &Service{
		store:       store,
		inbox:       inboxSvc,
		handoff:     handoffSvc,
		getSettings: getSettings,
		emit:        emit,
		seenKeys:    make(map[string]int64),
	}
}

// SeedDefaultTemplates installs default opt-in templates once when no rules exist yet.
func (s *Service) SeedDefaultTemplates() error {
	existing, err := s.store.ListAutomationRules()
	if err != nil || len(existing) > 0 {
		return err
	}
	now := time.Now().UnixMilli()
	templates := []storage.AutomationRule{
		{
			ID:          "tpl-tag-pdf",
			Name:        "Tag incoming PDFs as #document",
			Description: "Automatically labels received .pdf files inside Bridge Inbox.",
			Enabled:     false,
			TriggerType: "inbox_added",
			CondKind:    "document",
			CondContains: ".pdf",
			ActionType:  "add_tag",
			ActionParam: "document",
			CreatedAt:   now,
			UpdatedAt:   now,
		},
		{
			ID:             "tpl-move-screenshots",
			Name:           "Organize phone screenshots into Screenshots/",
			Description:    "Moves received screenshot images into Downloads/Bridge/Screenshots.",
			Enabled:        false,
			RequireConfirm: false,
			TriggerType:    "transfer_completed",
			CondContains:   "screenshot",
			ActionType:     "move_to_subfolder",
			ActionParam:    "Screenshots",
			CreatedAt:      now,
			UpdatedAt:      now,
		},
		{
			ID:          "tpl-pin-links",
			Name:        "Pin incoming web links for reading",
			Description: "Tags received URLs as #reading and pins them to Inbox.",
			Enabled:     false,
			TriggerType: "inbox_added",
			CondKind:    "url",
			ActionType:  "add_tag",
			ActionParam: "reading",
			CreatedAt:   now,
			UpdatedAt:   now,
		},
		{
			ID:             "tpl-open-handoff-url",
			Name:           "Prompt to open received Handoff links",
			Description:    "Shows a confirmation action whenever a Handoff URL arrives.",
			Enabled:        false,
			RequireConfirm: true,
			TriggerType:    "handoff_received",
			CondKind:       "url",
			ActionType:     "open_url",
			CreatedAt:      now,
			UpdatedAt:      now,
		},
	}
	for _, tpl := range templates {
		if err := s.store.UpsertAutomationRule(tpl); err != nil {
			return err
		}
	}
	return nil
}

// SaveRule validates and persists an automation rule (enforcing strict trigger/action allowlists).
func (s *Service) SaveRule(r storage.AutomationRule) (storage.AutomationRule, error) {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return r, errors.New("rule name is required")
	}
	if !allowedTriggers[r.TriggerType] {
		return r, fmt.Errorf("unsupported trigger type %q", r.TriggerType)
	}
	if !allowedActions[r.ActionType] {
		return r, fmt.Errorf("disallowed or unsupported action type %q", r.ActionType)
	}
	if r.ActionType == "move_to_subfolder" {
		if _, err := transfer.SanitizeRelativePath(r.ActionParam); err != nil {
			return r, fmt.Errorf("unsafe destination subfolder: %w", err)
		}
	}
	if r.ActionType == "add_tag" && strings.TrimSpace(r.ActionParam) == "" {
		return r, errors.New("add_tag action requires a tag name")
	}
	now := time.Now().UnixMilli()
	if r.ID == "" {
		r.ID = uuid.NewString()
		r.CreatedAt = now
	}
	if r.CreatedAt <= 0 {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	if err := s.store.UpsertAutomationRule(r); err != nil {
		return r, err
	}
	return r, nil
}

func (s *Service) ListRules() ([]storage.AutomationRule, error) {
	return s.store.ListAutomationRules()
}

func (s *Service) ToggleRule(id string, enabled bool) error {
	return s.store.ToggleAutomationRule(id, enabled)
}

func (s *Service) DeleteRule(id string) error {
	return s.store.DeleteAutomationRule(id)
}

func (s *Service) ListRuns(limit int) ([]storage.AutomationRun, error) {
	return s.store.ListAutomationRuns(limit)
}

// RespondRun approves or rejects a pending_confirm automation run.
func (s *Service) RespondRun(runID string, approve bool) (*storage.AutomationRun, error) {
	run, err := s.store.GetAutomationRun(runID)
	if err != nil || run == nil {
		return nil, errors.New("automation run not found")
	}
	if run.Status != "pending_confirm" {
		return run, nil
	}
	if !approve {
		_ = s.store.UpdateAutomationRunStatus(runID, "rejected", "Rejected by user", "")
		_ = s.store.RecordAuditLog("automation_rejected", "", "Rejected automation run \""+run.RuleName+"\"", "warning")
		return s.store.GetAutomationRun(runID)
	}
	err = s.executeAction(storage.AutomationRule{
		ID:          run.RuleID,
		Name:        run.RuleName,
		TriggerType: run.TriggerType,
		ActionType:  run.ActionType,
		ActionParam: run.ActionParam,
	}, evalContext{
		TargetID:  run.TargetID,
		TargetRef: run.TargetRef,
	})
	if err != nil {
		_ = s.store.UpdateAutomationRunStatus(runID, "failed", run.Summary, err.Error())
	} else {
		_ = s.store.UpdateAutomationRunStatus(runID, "success", "Approved & executed "+run.ActionType, "")
	}
	return s.store.GetAutomationRun(runID)
}

type evalContext struct {
	TriggerType string
	TargetID    string
	DeviceID    string
	Kind        string
	SearchText  string
	Tags        []string
	TargetRef   string // local file path, URL, or content depending on trigger
}

// HandleInboxAdded evaluates enabled rules matching inbox_added without looping.
func (s *Service) HandleInboxAdded(item storage.InboxItem) {
	s.evaluate(evalContext{
		TriggerType: "inbox_added",
		TargetID:    item.ID,
		DeviceID:    item.SourceDeviceID,
		Kind:        item.Kind,
		SearchText:  item.Title + "\n" + item.RelPath + "\n" + item.Body,
		Tags:        item.Tags,
		TargetRef:   firstNonEmpty(item.LocalPath, item.Body),
	})
}

// HandleTransferCompleted evaluates enabled rules matching completed incoming transfers.
func (s *Service) HandleTransferCompleted(tr storage.TransferRecord) {
	if tr.Direction != "receive" || tr.Status != storage.StatusCompleted {
		return
	}
	for _, it := range tr.Items {
		if it.Status == "skipped" || it.FinalPath == "" {
			continue
		}
		s.evaluate(evalContext{
			TriggerType: "transfer_completed",
			TargetID:    it.ID,
			DeviceID:    tr.PeerDeviceID,
			Kind:        tr.Kind,
			SearchText:  it.RelPath + "\n" + it.FinalPath,
			TargetRef:   it.FinalPath,
		})
	}
}

// HandleHandoffReceived evaluates enabled rules matching incoming handoffs.
func (s *Service) HandleHandoffReceived(pkg storage.HandoffPackage) {
	s.evaluate(evalContext{
		TriggerType: "handoff_received",
		TargetID:    pkg.ID,
		DeviceID:    pkg.SourceDeviceID,
		Kind:        pkg.ContentType,
		SearchText:  pkg.Title + "\n" + pkg.URL + "\n" + pkg.SelectedText + "\n" + pkg.Note,
		Tags:        pkg.Tags,
		TargetRef:   firstNonEmpty(pkg.URL, pkg.FileRef),
	})
}

// HandleClipboardReceived evaluates enabled rules matching remote clipboard payloads.
func (s *Service) HandleClipboardReceived(entry storage.ClipboardEntry) {
	s.evaluate(evalContext{
		TriggerType: "clipboard_received",
		TargetID:    entry.ID,
		DeviceID:    entry.PeerDeviceID,
		Kind:        entry.ContentType,
		SearchText:  entry.Content,
		TargetRef:   entry.Content,
	})
}

func (s *Service) evaluate(ctx evalContext) {
	rules, err := s.store.ListAutomationRules()
	if err != nil {
		return
	}
	for _, rule := range rules {
		if !rule.Enabled || rule.TriggerType != ctx.TriggerType {
			continue
		}
		if !matchesConditions(rule, ctx) {
			continue
		}
		if !s.markSeenOnce(rule.ID + ":" + ctx.TargetID) {
			continue // Loop prevention
		}
		run := storage.AutomationRun{
			ID:          uuid.NewString(),
			RuleID:      rule.ID,
			RuleName:    rule.Name,
			TriggerType: ctx.TriggerType,
			TargetID:    ctx.TargetID,
			TargetRef:   ctx.TargetRef,
			ActionType:  rule.ActionType,
			ActionParam: rule.ActionParam,
			CreatedAt:   time.Now().UnixMilli(),
		}
		if rule.RequireConfirm {
			run.Status = "pending_confirm"
			run.Summary = fmt.Sprintf("Awaiting confirmation for %s", rule.ActionType)
			_ = s.store.RecordAutomationRun(run)
			if s.emit != nil {
				s.emit("automation:confirm", run)
			}
			continue
		}
		if err := s.executeAction(rule, ctx); err != nil {
			run.Status = "failed"
			run.ErrorMsg = err.Error()
			run.Summary = fmt.Sprintf("Failed: %v", err)
		} else {
			run.Status = "success"
			run.Summary = fmt.Sprintf("Executed %s (%s)", rule.ActionType, rule.ActionParam)
		}
		_ = s.store.RecordAutomationRun(run)
		if s.emit != nil {
			s.emit("automation:run", run)
		}
	}
}

func (s *Service) executeAction(rule storage.AutomationRule, ctx evalContext) error {
	switch rule.ActionType {
	case "add_tag":
		if s.inbox == nil {
			return errors.New("inbox service unavailable")
		}
		it, err := s.inbox.Get(ctx.TargetID)
		if err != nil || it == nil {
			return errors.New("target inbox item not found")
		}
		tags := inbox.NormalizeTags(append(it.Tags, rule.ActionParam))
		if err := s.inbox.UpdateTags(it.ID, tags); err != nil {
			return err
		}
		if s.emit != nil {
			s.emit("inbox:updated", it.ID)
		}
		return nil

	case "pin_inbox":
		if s.inbox == nil {
			return errors.New("inbox service unavailable")
		}
		if err := s.inbox.SetPinned(ctx.TargetID, true); err != nil {
			return err
		}
		if s.emit != nil {
			s.emit("inbox:updated", ctx.TargetID)
		}
		return nil

	case "save_to_inbox":
		if rule.TriggerType == "handoff_received" && s.handoff != nil {
			saved, err := s.handoff.SaveToInbox(ctx.TargetID)
			if err != nil {
				return err
			}
			if s.emit != nil {
				s.emit("inbox:updated", saved)
			}
			return nil
		}
		return nil

	case "move_to_subfolder":
		if ctx.TargetRef == "" {
			return errors.New("no file path to move")
		}
		cfg := s.getSettings()
		downloadDir := cfg.DownloadDir
		if strings.HasPrefix(downloadDir, "~/") {
			if home, hErr := os.UserHomeDir(); hErr == nil {
				downloadDir = filepath.Join(home, downloadDir[2:])
			}
		}
		absRoot, err := filepath.Abs(downloadDir)
		if err != nil {
			return fmt.Errorf("resolve download directory: %w", err)
		}
		realRoot, err := filepath.EvalSymlinks(absRoot)
		if err != nil {
			return fmt.Errorf("evaluate download directory: %w", err)
		}
		srcInfo, err := os.Lstat(ctx.TargetRef)
		if err != nil {
			return fmt.Errorf("source file unavailable: %w", err)
		}
		if srcInfo.Mode()&os.ModeSymlink != 0 || !srcInfo.Mode().IsRegular() {
			return errors.New("source file must be a regular non-symlink file")
		}
		realSrc, err := filepath.EvalSymlinks(ctx.TargetRef)
		if err != nil {
			return fmt.Errorf("resolve source file: %w", err)
		}
		relSrc, err := filepath.Rel(realRoot, realSrc)
		if err != nil || relSrc == "." || relSrc == ".." || strings.HasPrefix(relSrc, ".."+string(filepath.Separator)) {
			return errors.New("source file must reside inside download directory")
		}
		safeSub, err := transfer.SanitizeRelativePath(rule.ActionParam)
		if err != nil {
			return err
		}
		relDest := filepath.ToSlash(filepath.Join(safeSub, filepath.Base(realSrc)))
		destPath, err := transfer.ResolveSafeDestination(realRoot, relDest)
		if err != nil {
			return err
		}
		if filepath.Clean(realSrc) == filepath.Clean(destPath) {
			return nil
		}
		destPath = uniqueFilePath(destPath)
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return err
		}
		if err := os.Rename(realSrc, destPath); err != nil {
			return err
		}
		_ = s.store.RecordAuditLog("automation_move_file", "", "Moved "+filepath.Base(realSrc)+" to "+safeSub, "info")
		return nil

	case "open_url":
		safe, err := handoff.ValidateHTTPURL(ctx.TargetRef)
		if err != nil || safe == "" {
			return errors.New("no valid http/https URL to open")
		}
		if s.emit != nil {
			s.emit("automation:open_url", safe)
		}
		return nil

	default:
		return fmt.Errorf("disallowed action %q", rule.ActionType)
	}
}

func matchesConditions(rule storage.AutomationRule, ctx evalContext) bool {
	if rule.CondDeviceID != "" && rule.CondDeviceID != ctx.DeviceID {
		return false
	}
	if rule.CondKind != "" && !strings.EqualFold(rule.CondKind, ctx.Kind) {
		return false
	}
	if rule.CondContains != "" && !strings.Contains(strings.ToLower(ctx.SearchText), strings.ToLower(rule.CondContains)) {
		return false
	}
	if rule.CondTag != "" {
		want := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rule.CondTag), "#"))
		found := false
		for _, t := range ctx.Tags {
			if strings.ToLower(t) == want {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (s *Service) markSeenOnce(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixMilli()
	if _, ok := s.seenKeys[key]; ok {
		return false
	}
	if len(s.seenKeys) > 1000 {
		for k := range s.seenKeys {
			delete(s.seenKeys, k)
			break
		}
	}
	s.seenKeys[key] = now
	return true
}

func uniqueFilePath(target string) string {
	if _, err := os.Stat(target); os.IsNotExist(err) {
		return target
	}
	ext := filepath.Ext(target)
	stem := strings.TrimSuffix(target, ext)
	for i := 1; i < 1000; i++ {
		cand := fmt.Sprintf("%s-%d%s", stem, i, ext)
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return target
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
