package main

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/bridge-connect/bridge/core/pkg/bridge"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App exposes Bridge Core Engine capabilities to the Wails React frontend.
type App struct {
	ctx         context.Context
	engine      *bridge.Engine
	clipWatcher *ClipboardWatcher
}

// NewApp creates a new App instance.
func NewApp() *App {
	return &App{}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	eng, err := bridge.NewEngine(bridge.Config{})
	if err != nil {
		runtime.LogErrorf(ctx, "bridge init error: %v", err)
		return
	}
	a.engine = eng
	a.engine.Subscribe(func(ev bridge.Event) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, ev.Type, ev.Payload)
		}
		a.maybeNotifyDesktopEvent(ev)
	})
	if err := a.engine.Start(ctx); err != nil {
		runtime.LogErrorf(ctx, "bridge start error: %v", err)
	}
	a.clipWatcher = NewClipboardWatcher(a.engine)
	a.clipWatcher.Start(ctx)
}

func (a *App) shutdown(ctx context.Context) {
	if a.clipWatcher != nil {
		a.clipWatcher.Stop()
	}
	if a.engine != nil {
		stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = a.engine.Stop(stopCtx)
	}
}

func (a *App) GetIdentity() (bridge.LocalIdentityInfo, error) {
	if a.engine == nil {
		return bridge.LocalIdentityInfo{}, fmt.Errorf("engine not initialized")
	}
	return a.engine.Identity(), nil
}

func (a *App) GetSettings() (bridge.Settings, error) {
	if a.engine == nil {
		return bridge.Settings{}, fmt.Errorf("engine not initialized")
	}
	return a.engine.GetSettings(), nil
}

func (a *App) UpdateSettings(s bridge.Settings) error {
	if err := a.engine.UpdateSettings(s); err != nil {
		return err
	}
	_ = configureLaunchAtStartup(s.LaunchAtStartup)
	return nil
}

func (a *App) ListAuditLogs(limit int) ([]bridge.AuditLogEntry, error) {
	if a.engine == nil {
		return nil, fmt.Errorf("engine not initialized")
	}
	return a.engine.ListAuditLogs(limit)
}

func (a *App) ListInboxItems(filter bridge.InboxFilter) ([]bridge.InboxItem, error) {
	if a.engine == nil {
		return nil, fmt.Errorf("engine not initialized")
	}
	return a.engine.ListInboxItems(filter)
}

func (a *App) CreateInboxNote(title, body string, tags []string) (bridge.InboxItem, error) {
	if a.engine == nil {
		return bridge.InboxItem{}, fmt.Errorf("engine not initialized")
	}
	return a.engine.CreateInboxNote(title, body, tags)
}

func (a *App) ToggleInboxPin(id string, pinned bool) error {
	return a.engine.ToggleInboxPin(id, pinned)
}

func (a *App) SetInboxArchived(id string, archived bool) error {
	return a.engine.SetInboxArchived(id, archived)
}

func (a *App) UpdateInboxTags(id string, tags []string) error {
	return a.engine.UpdateInboxTags(id, tags)
}

func (a *App) TrashInboxItem(id string) error {
	return a.engine.TrashInboxItem(id)
}

func (a *App) RestoreInboxItem(id string) error {
	return a.engine.RestoreInboxItem(id)
}

func (a *App) EmptyInboxTrash() (int64, error) {
	return a.engine.EmptyInboxTrash()
}

func (a *App) SendHandoff(deviceID, contentType, title, rawURL, selectedText, note, fileRef string, tags []string) (bridge.HandoffPackage, error) {
	return a.engine.SendHandoff(a.ctx, deviceID, contentType, title, rawURL, selectedText, note, fileRef, tags)
}

func (a *App) ListHandoffs(status string, limit int) ([]bridge.HandoffPackage, error) {
	return a.engine.ListHandoffs(status, limit)
}

func (a *App) OpenHandoff(id string) (*bridge.HandoffPackage, error) {
	h, err := a.engine.OpenHandoff(id)
	if err != nil || h == nil {
		return h, err
	}
	if h.URL != "" {
		_ = a.OpenSafeURL(h.URL)
	} else if h.FileRef != "" {
		_ = a.OpenTransferLocation(h.FileRef)
	}
	return h, nil
}

func (a *App) DismissHandoff(id string) error {
	return a.engine.DismissHandoff(id)
}

func (a *App) SaveHandoffToInbox(id string) (bridge.InboxItem, error) {
	return a.engine.SaveHandoffToInbox(id)
}

func (a *App) SearchUniversal(q bridge.SearchQuery) ([]bridge.SearchResult, error) {
	if a.engine == nil {
		return nil, fmt.Errorf("engine not initialized")
	}
	return a.engine.SearchUniversal(q)
}

func (a *App) ReindexUniversalSearch() error {
	return a.engine.ReindexUniversalSearch()
}

func (a *App) AnalyzeInboxItem(id string) (bridge.AnalysisResult, error) {
	return a.engine.AnalyzeInboxItem(id)
}

func (a *App) FindRelatedInboxItems(id string, limit int) ([]bridge.InboxItem, error) {
	return a.engine.FindRelatedInboxItems(id, limit)
}

func (a *App) ListAutomationRules() ([]bridge.AutomationRule, error) {
	if a.engine == nil {
		return nil, fmt.Errorf("engine not initialized")
	}
	return a.engine.ListAutomationRules()
}

func (a *App) SaveAutomationRule(rule bridge.AutomationRule) (bridge.AutomationRule, error) {
	return a.engine.SaveAutomationRule(rule)
}

func (a *App) ToggleAutomationRule(id string, enabled bool) error {
	return a.engine.ToggleAutomationRule(id, enabled)
}

func (a *App) DeleteAutomationRule(id string) error {
	return a.engine.DeleteAutomationRule(id)
}

func (a *App) ListAutomationRuns(limit int) ([]bridge.AutomationRun, error) {
	if a.engine == nil {
		return nil, fmt.Errorf("engine not initialized")
	}
	return a.engine.ListAutomationRuns(limit)
}

func (a *App) RespondAutomationRun(runID string, approve bool) (*bridge.AutomationRun, error) {
	return a.engine.RespondAutomationRun(runID, approve)
}

func (a *App) GetRelayStatus() (bridge.RelayStatus, error) {
	if a.engine == nil {
		return bridge.RelayStatus{}, fmt.Errorf("engine not initialized")
	}
	return a.engine.GetRelayStatus(), nil
}

func (a *App) OpenSafeURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return err
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return fmt.Errorf("unsafe URL scheme: %s", u.Scheme)
	}
	if a.ctx != nil {
		runtime.BrowserOpenURL(a.ctx, u.String())
	}
	return nil
}

func (a *App) QuitApp() {
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

func (a *App) showWindow() {
	if a.ctx == nil {
		return
	}
	runtime.WindowUnminimise(a.ctx)
	runtime.Show(a.ctx)
}

func (a *App) ChooseDownloadDir() (string, error) {
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title:                "Select Bridge Download Folder",
		CanCreateDirectories: true,
	})
	if err != nil || dir == "" {
		return "", err
	}
	s := a.engine.GetSettings()
	s.DownloadDir = dir
	if err := a.engine.UpdateSettings(s); err != nil {
		return "", err
	}
	return dir, nil
}

func (a *App) GenerateQR() (bridge.QRResult, error) {
	return a.engine.GenerateQR()
}

func (a *App) PairByQR(rawURI string) (bridge.PairResponse, error) {
	return a.engine.PairByQR(a.ctx, rawURI)
}

func (a *App) PairManual(addr, pin string) (bridge.PairResponse, error) {
	return a.engine.PairManual(a.ctx, addr, pin)
}

func (a *App) ConfirmPendingPairing(sessionID string) (bridge.TrustedDevice, error) {
	return a.engine.ConfirmPendingPairing(sessionID)
}

func (a *App) RejectPendingPairing(sessionID string) {
	a.engine.RejectPendingPairing(sessionID)
}

func (a *App) ListPendingPairings() []bridge.PendingSession {
	if a.engine == nil {
		return nil
	}
	return a.engine.ListPendingPairings()
}

func (a *App) ListDiscoveredPeers() []bridge.DiscoveredPeer {
	if a.engine == nil {
		return nil
	}
	return a.engine.ListDiscoveredPeers()
}

func (a *App) ProbeEndpoint(addr string) (bridge.DiagnosticReport, error) {
	_, report, err := a.engine.ProbeEndpoint(a.ctx, addr)
	return report, err
}

func (a *App) ListTrustedDevices(includeRevoked bool) ([]bridge.TrustedDevice, error) {
	return a.engine.ListTrustedDevices(includeRevoked)
}

func (a *App) UpdateTrustedDevice(d bridge.TrustedDevice) error {
	return a.engine.UpdateTrustedDevice(d)
}

func (a *App) RevokeDevice(deviceID string) error {
	return a.engine.RevokeDevice(deviceID)
}

func (a *App) DeleteDevice(deviceID string) error {
	return a.engine.DeleteDevice(deviceID)
}

func (a *App) SelectFilesAndSend(deviceID string) (*bridge.TransferRecord, error) {
	files, err := runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Files to Send via Bridge",
	})
	if err != nil || len(files) == 0 {
		return nil, err
	}
	return a.engine.SendFiles(a.ctx, deviceID, files)
}

func (a *App) SelectFolderAndSend(deviceID string) (*bridge.TransferRecord, error) {
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Folder to Send via Bridge",
	})
	if err != nil || dir == "" {
		return nil, err
	}
	return a.engine.SendFiles(a.ctx, deviceID, []string{dir})
}

func (a *App) SendPaths(deviceID string, paths []string) (*bridge.TransferRecord, error) {
	return a.engine.SendFiles(a.ctx, deviceID, paths)
}

func (a *App) SendText(deviceID, text string) (*bridge.TransferRecord, error) {
	return a.engine.SendText(a.ctx, deviceID, text)
}

func (a *App) RespondIncomingTransfer(transferID string, accept bool, policy string) (*bridge.TransferRecord, error) {
	return a.engine.RespondIncomingTransfer(transferID, accept, bridge.ConflictPolicy(policy))
}

func (a *App) PauseTransfer(transferID string) error {
	return a.engine.PauseTransfer(transferID)
}

func (a *App) ResumeTransfer(transferID string) error {
	return a.engine.ResumeTransfer(transferID)
}

func (a *App) CancelTransfer(transferID string) error {
	return a.engine.CancelTransfer(a.ctx, transferID)
}

func (a *App) ListTransfers(query string, limit int) ([]bridge.TransferRecord, error) {
	return a.engine.ListTransfers(query, limit)
}

func (a *App) PushClipboard(deviceID, content string) (bridge.ClipboardEntry, error) {
	return a.engine.PushClipboard(a.ctx, deviceID, content, "")
}

func (a *App) SetClipboardPaused(paused bool) {
	a.engine.SetClipboardPaused(paused)
}

func (a *App) IsClipboardPaused() bool {
	return a.engine.IsClipboardPaused()
}

func (a *App) ListClipboardHistory(limit int) ([]bridge.ClipboardEntry, error) {
	return a.engine.ListClipboardHistory(limit)
}

func (a *App) OpenTransferLocation(targetPath string) error {
	if targetPath == "" {
		return nil
	}
	dir := filepath.Dir(targetPath)
	switch goruntime.GOOS {
	case "darwin":
		return exec.Command("open", "-R", targetPath).Start()
	case "windows":
		return exec.Command("explorer", "/select,", targetPath).Start()
	default:
		return exec.Command("xdg-open", dir).Start()
	}
}

func (a *App) PickShareFiles() ([]string, error) {
	files, err := runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Files for Temporary LAN Share Link",
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

func (a *App) CreateShareLink(in bridge.CreateShareInput) (bridge.ShareLink, error) {
	if a.engine == nil {
		return bridge.ShareLink{}, fmt.Errorf("engine not initialized")
	}
	return a.engine.CreateShareLink(in)
}

func (a *App) ListShareLinks() ([]bridge.ShareLink, error) {
	if a.engine == nil {
		return nil, fmt.Errorf("engine not initialized")
	}
	return a.engine.ListShareLinks(), nil
}

func (a *App) RevokeShareLink(id string) error {
	if a.engine == nil {
		return fmt.Errorf("engine not initialized")
	}
	return a.engine.RevokeShareLink(id)
}

func (a *App) ChooseAndApproveFolder(alias string) (bridge.ApprovedFolder, error) {
	if a.engine == nil {
		return bridge.ApprovedFolder{}, fmt.Errorf("engine not initialized")
	}
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Folder to Share Read-Only with Paired Devices",
	})
	if err != nil || dir == "" {
		return bridge.ApprovedFolder{}, err
	}
	return a.engine.AddApprovedFolder(alias, dir, nil)
}

func (a *App) ListApprovedFolders() ([]bridge.ApprovedFolder, error) {
	if a.engine == nil {
		return nil, fmt.Errorf("engine not initialized")
	}
	return a.engine.ListApprovedFolders()
}

func (a *App) RemoveApprovedFolder(id string) error {
	if a.engine == nil {
		return fmt.Errorf("engine not initialized")
	}
	return a.engine.RemoveApprovedFolder(id)
}

func (a *App) BrowsePeerRoots(deviceID string) ([]bridge.RemoteFolderRoot, error) {
	if a.engine == nil {
		return nil, fmt.Errorf("engine not initialized")
	}
	return a.engine.BrowsePeerRoots(a.ctx, deviceID)
}

func (a *App) BrowsePeerFolder(deviceID, folderID, subPath string) (bridge.RemoteFolderListing, error) {
	if a.engine == nil {
		return bridge.RemoteFolderListing{}, fmt.Errorf("engine not initialized")
	}
	return a.engine.BrowsePeerFolder(a.ctx, deviceID, folderID, subPath)
}

func (a *App) PullPeerFile(deviceID, folderID, relPath string) (bridge.InboxItem, error) {
	if a.engine == nil {
		return bridge.InboxItem{}, fmt.Errorf("engine not initialized")
	}
	return a.engine.PullPeerFile(a.ctx, deviceID, folderID, relPath)
}

func (a *App) GetExtensionConfig() (bridge.ExtensionConfig, error) {
	if a.engine == nil {
		return bridge.ExtensionConfig{}, fmt.Errorf("engine not initialized")
	}
	return a.engine.GetExtensionConfig(), nil
}

func (a *App) RotateExtensionToken() (bridge.ExtensionConfig, error) {
	if a.engine == nil {
		return bridge.ExtensionConfig{}, fmt.Errorf("engine not initialized")
	}
	return a.engine.RotateExtensionToken()
}
