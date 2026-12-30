package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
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
	ctx               context.Context
	engine            *bridge.Engine
	clipWatcher       *ClipboardWatcher
	screenshotWatcher *ScreenshotWatcher
	pendingSendPaths  []string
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
	a.engine.SetBatteryProvider(readLocalBattery)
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
	a.screenshotWatcher = NewScreenshotWatcher(a.engine)
	a.screenshotWatcher.Start(ctx)
	if len(a.pendingSendPaths) > 0 {
		paths := append([]string(nil), a.pendingSendPaths...)
		a.pendingSendPaths = nil
		go func() {
			time.Sleep(1500 * time.Millisecond)
			a.SendPathsToDefaultPeer(paths)
		}()
	}
}

func (a *App) shutdown(ctx context.Context) {
	if a.screenshotWatcher != nil {
		a.screenshotWatcher.Stop()
	}
	if a.clipWatcher != nil {
		a.clipWatcher.Stop()
	}
	if a.engine != nil {
		stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = a.engine.Stop(stopCtx)
	}
}

func (a *App) requireEngine() (*bridge.Engine, error) {
	if a.engine == nil {
		return nil, fmt.Errorf("engine not initialized")
	}
	return a.engine, nil
}

func (a *App) GetIdentity() (bridge.LocalIdentityInfo, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.LocalIdentityInfo{}, err
	}
	return eng.Identity(), nil
}

func (a *App) GetSettings() (bridge.Settings, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.Settings{}, err
	}
	return eng.GetSettings(), nil
}

func (a *App) UpdateSettings(s bridge.Settings) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	if err := eng.UpdateSettings(s); err != nil {
		return err
	}
	_ = configureLaunchAtStartup(s.LaunchAtStartup)
	return nil
}

func (a *App) ListAuditLogs(limit int) ([]bridge.AuditLogEntry, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.ListAuditLogs(limit)
}

func (a *App) ListInboxItems(filter bridge.InboxFilter) ([]bridge.InboxItem, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.ListInboxItems(filter)
}

func (a *App) CreateInboxNote(title, body string, tags []string) (bridge.InboxItem, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.InboxItem{}, err
	}
	return eng.CreateInboxNote(title, body, tags)
}

func (a *App) ToggleInboxPin(id string, pinned bool) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.ToggleInboxPin(id, pinned)
}

func (a *App) SetInboxArchived(id string, archived bool) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.SetInboxArchived(id, archived)
}

func (a *App) UpdateInboxTags(id string, tags []string) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.UpdateInboxTags(id, tags)
}

func (a *App) TrashInboxItem(id string) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.TrashInboxItem(id)
}

func (a *App) RestoreInboxItem(id string) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.RestoreInboxItem(id)
}

func (a *App) EmptyInboxTrash() (int64, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return 0, err
	}
	return eng.EmptyInboxTrash()
}

func (a *App) SendHandoff(deviceID, contentType, title, rawURL, selectedText, note, fileRef string, tags []string) (bridge.HandoffPackage, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.HandoffPackage{}, err
	}
	return eng.SendHandoff(a.ctx, deviceID, contentType, title, rawURL, selectedText, note, fileRef, tags)
}

func (a *App) ListHandoffs(status string, limit int) ([]bridge.HandoffPackage, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.ListHandoffs(status, limit)
}

func (a *App) OpenHandoff(id string) (*bridge.HandoffPackage, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	h, err := eng.OpenHandoff(id)
	if err != nil || h == nil {
		return h, err
	}
	if h.URL != "" {
		_ = a.OpenSafeURL(h.URL)
	} else if h.FileRef != "" {
		if safePath, sErr := resolveInsideDownloadDir(eng.GetSettings().DownloadDir, h.FileRef); sErr == nil {
			_ = a.OpenTransferLocation(safePath)
		} else {
			return h, sErr
		}
	}
	return h, nil
}

func (a *App) DismissHandoff(id string) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.DismissHandoff(id)
}

func (a *App) SaveHandoffToInbox(id string) (bridge.InboxItem, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.InboxItem{}, err
	}
	return eng.SaveHandoffToInbox(id)
}

func (a *App) SearchUniversal(q bridge.SearchQuery) ([]bridge.SearchResult, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.SearchUniversal(q)
}

func (a *App) ReindexUniversalSearch() error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.ReindexUniversalSearch()
}

func (a *App) AnalyzeInboxItem(id string) (bridge.AnalysisResult, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.AnalysisResult{}, err
	}
	return eng.AnalyzeInboxItem(id)
}

func (a *App) FindRelatedInboxItems(id string, limit int) ([]bridge.InboxItem, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.FindRelatedInboxItems(id, limit)
}

func (a *App) ListAutomationRules() ([]bridge.AutomationRule, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.ListAutomationRules()
}

func (a *App) SaveAutomationRule(rule bridge.AutomationRule) (bridge.AutomationRule, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.AutomationRule{}, err
	}
	return eng.SaveAutomationRule(rule)
}

func (a *App) ToggleAutomationRule(id string, enabled bool) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.ToggleAutomationRule(id, enabled)
}

func (a *App) DeleteAutomationRule(id string) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.DeleteAutomationRule(id)
}

func (a *App) ListAutomationRuns(limit int) ([]bridge.AutomationRun, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.ListAutomationRuns(limit)
}

func (a *App) RespondAutomationRun(runID string, approve bool) (*bridge.AutomationRun, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.RespondAutomationRun(runID, approve)
}

func (a *App) GetRelayStatus() (bridge.RelayStatus, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.RelayStatus{}, err
	}
	return eng.GetRelayStatus(), nil
}

func (a *App) CheckForUpdates() (UpdateCheckResult, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return checkLatestGitHubRelease(ctx, latestReleaseAPI, appVersion)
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
	eng, err := a.requireEngine()
	if err != nil {
		return "", err
	}
	dir, err := openNativeDirectoryDialog(a.ctx, "Choose Bridge Download Folder")
	if err != nil || dir == "" {
		return "", err
	}
	s := eng.GetSettings()
	s.DownloadDir = dir
	if err := eng.UpdateSettings(s); err != nil {
		return "", err
	}
	return dir, nil
}

func (a *App) GenerateQR() (bridge.QRResult, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.QRResult{}, err
	}
	return eng.GenerateQR()
}

func (a *App) PairByQR(rawURI string) (bridge.PairResponse, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.PairResponse{}, err
	}
	return eng.PairByQR(a.ctx, rawURI)
}

func (a *App) PairManual(addr, pin string) (bridge.PairResponse, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.PairResponse{}, err
	}
	return eng.PairManual(a.ctx, addr, pin)
}

func (a *App) ConfirmPendingPairing(sessionID string) (bridge.TrustedDevice, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.TrustedDevice{}, err
	}
	return eng.ConfirmPendingPairing(sessionID)
}

func (a *App) RejectPendingPairing(sessionID string) {
	if eng, err := a.requireEngine(); err == nil {
		eng.RejectPendingPairing(sessionID)
	}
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
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.DiagnosticReport{}, err
	}
	_, report, err := eng.ProbeEndpoint(a.ctx, addr)
	return report, err
}

func (a *App) ListTrustedDevices(includeRevoked bool) ([]bridge.TrustedDevice, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.ListTrustedDevices(includeRevoked)
}

func (a *App) UpdateTrustedDevice(d bridge.TrustedDevice) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.UpdateTrustedDevice(d)
}

func (a *App) RevokeDevice(deviceID string) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.RevokeDevice(deviceID)
}

func (a *App) DeleteDevice(deviceID string) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.DeleteDevice(deviceID)
}

func (a *App) SelectFilesAndSend(deviceID string) (*bridge.TransferRecord, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	files, err := openNativeFilesDialog(a.ctx, "Select Files to Send via Bridge")
	if err != nil || len(files) == 0 {
		return nil, err
	}
	return eng.SendFiles(a.ctx, deviceID, files)
}

func (a *App) SelectFolderAndSend(deviceID string) (*bridge.TransferRecord, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	dir, err := openNativeDirectoryDialog(a.ctx, "Select Folder to Send via Bridge")
	if err != nil || dir == "" {
		return nil, err
	}
	return eng.SendFiles(a.ctx, deviceID, []string{dir})
}

func (a *App) SendPaths(deviceID string, paths []string) (*bridge.TransferRecord, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.SendFiles(a.ctx, deviceID, paths)
}

func (a *App) SendText(deviceID, text string) (*bridge.TransferRecord, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.SendText(a.ctx, deviceID, text)
}

func (a *App) RespondIncomingTransfer(transferID string, accept bool, policy string) (*bridge.TransferRecord, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.RespondIncomingTransfer(transferID, accept, bridge.ConflictPolicy(policy))
}

func (a *App) PauseTransfer(transferID string) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.PauseTransfer(transferID)
}

func (a *App) ResumeTransfer(transferID string) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.ResumeTransfer(transferID)
}

func (a *App) CancelTransfer(transferID string) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	return eng.CancelTransfer(a.ctx, transferID)
}

func (a *App) ListTransfers(query string, limit int) ([]bridge.TransferRecord, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.ListTransfers(query, limit)
}

func (a *App) PushClipboard(deviceID, content string) (bridge.ClipboardEntry, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.ClipboardEntry{}, err
	}
	return eng.PushClipboard(a.ctx, deviceID, content, "")
}

func (a *App) SetClipboardPaused(paused bool) {
	if eng, err := a.requireEngine(); err == nil {
		eng.SetClipboardPaused(paused)
	}
}

func (a *App) IsClipboardPaused() bool {
	eng, err := a.requireEngine()
	if err != nil {
		return true
	}
	return eng.IsClipboardPaused()
}

func (a *App) ListClipboardHistory(limit int) ([]bridge.ClipboardEntry, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.ListClipboardHistory(limit)
}

func validateLocalRevealPath(targetPath string) (string, error) {
	cleaned := strings.TrimSpace(targetPath)
	if cleaned == "" {
		return "", nil
	}
	if strings.HasPrefix(cleaned, `\\`) || strings.HasPrefix(cleaned, "//") {
		return "", fmt.Errorf("UNC/network paths are not allowed")
	}
	if strings.ContainsRune(cleaned, '\x00') {
		return "", fmt.Errorf("invalid path")
	}
	absPath, err := filepath.Abs(cleaned)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(absPath); err != nil {
		return "", fmt.Errorf("path unavailable: %w", err)
	}
	return absPath, nil
}

func resolveInsideDownloadDir(downloadDir, relRef string) (string, error) {
	ref := strings.TrimSpace(relRef)
	if ref == "" || strings.HasPrefix(ref, `\\`) || strings.HasPrefix(ref, "//") || strings.ContainsRune(ref, '\x00') {
		return "", fmt.Errorf("unsafe file reference")
	}
	norm := strings.ReplaceAll(ref, `\`, "/")
	if strings.HasPrefix(norm, "/") || (len(norm) >= 2 && norm[1] == ':') {
		return "", fmt.Errorf("absolute file references are not allowed")
	}
	root := downloadDir
	if strings.HasPrefix(root, "~/") {
		if home, hErr := os.UserHomeDir(); hErr == nil {
			root = filepath.Join(home, root[2:])
		}
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", err
	}
	candidate := filepath.Join(realRoot, filepath.FromSlash(norm))
	realCand, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("file not found in download directory: %w", err)
	}
	rel, err := filepath.Rel(realRoot, realCand)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("file reference escapes download directory")
	}
	return realCand, nil
}

func (a *App) OpenTransferLocation(targetPath string) error {
	safePath, err := validateLocalRevealPath(targetPath)
	if err != nil || safePath == "" {
		return err
	}
	dir := filepath.Dir(safePath)
	switch goruntime.GOOS {
	case "darwin":
		return exec.Command("open", "-R", safePath).Start()
	case "windows":
		return exec.Command("explorer", "/select,", safePath).Start()
	default:
		return exec.Command("xdg-open", dir).Start()
	}
}

func (a *App) PickShareFiles() ([]string, error) {
	files, err := openNativeFilesDialog(a.ctx, "Select Files for Temporary LAN Share Link")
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
	dir, err := openNativeDirectoryDialog(a.ctx, "Select Folder to Share Read-Only with Paired Devices")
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

func (a *App) PingDevice(deviceID, reason string) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	return eng.PingDevice(ctx, deviceID, reason)
}

func (a *App) ListMirroredNotifications() ([]bridge.MirroredNotification, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return nil, err
	}
	return eng.ListMirroredNotifications(), nil
}

func (a *App) DismissMirroredNotification(id string) error {
	eng, err := a.requireEngine()
	if err != nil {
		return err
	}
	eng.DismissMirroredNotification(id)
	return nil
}

func (a *App) CopyTextToClipboard(text string) error {
	if a.clipWatcher != nil {
		return a.clipWatcher.WriteLocalWithoutBroadcast(text)
	}
	return writeOSClipboard(text)
}

func (a *App) GetShellIntegrationStatus() map[string]any {
	return map[string]any{
		"installed": isShellIntegrationInstalled(),
		"label":     shellIntegrationLabel(),
	}
}

func (a *App) InstallShellIntegration() error {
	return installShellIntegration()
}

func (a *App) UninstallShellIntegration() error {
	return uninstallShellIntegration()
}

func (a *App) TestRelayServer(rawURL string) (bridge.RelayProbeResult, error) {
	eng, err := a.requireEngine()
	if err != nil {
		return bridge.RelayProbeResult{}, err
	}
	return eng.TestRelayServer(a.ctx, rawURL), nil
}

func (a *App) defaultTargetDevice() (bridge.TrustedDevice, bool) {
	if a.engine == nil {
		return bridge.TrustedDevice{}, false
	}
	trusted, err := a.engine.ListTrustedDevices(false)
	if err != nil || len(trusted) == 0 {
		return bridge.TrustedDevice{}, false
	}
	online := make(map[string]bool)
	for _, p := range a.engine.ListDiscoveredPeers() {
		if p.Online {
			online[p.DeviceID] = true
		}
	}
	for _, d := range trusted {
		if d.Favorite && online[d.DeviceID] {
			return d, true
		}
	}
	for _, d := range trusted {
		if online[d.DeviceID] {
			return d, true
		}
	}
	return trusted[0], true
}

func (a *App) SendPathsToDefaultPeer(paths []string) {
	if a.engine == nil || len(paths) == 0 {
		return
	}
	dev, ok := a.defaultTargetDevice()
	if !ok {
		dispatchNativeNotification("Bridge", "Pair a device before dropping files.")
		a.showWindow()
		return
	}
	if _, err := a.engine.SendFiles(context.Background(), dev.DeviceID, paths); err != nil {
		dispatchNativeNotification("Bridge · Send Failed", err.Error())
		return
	}
	dispatchNativeNotification("Bridge · Sending", fmt.Sprintf("Sending %d item(s) to %s", len(paths), dev.Name))
}

func (a *App) PickAndSendFilesToDefaultPeer() {
	go func() {
		dev, ok := a.defaultTargetDevice()
		if !ok {
			a.showWindow()
			return
		}
		files, err := openNativeFilesDialog(a.ctx, "Select Files to Send to "+dev.Name)
		if err != nil || len(files) == 0 {
			return
		}
		a.SendPathsToDefaultPeer(files)
	}()
}

func (a *App) SendClipboardToDefaultPeer() {
	go func() {
		if a.engine == nil {
			return
		}
		dev, ok := a.defaultTargetDevice()
		if !ok {
			dispatchNativeNotification("Bridge", "Pair a device before sending clipboard.")
			a.showWindow()
			return
		}
		text, sourceApp, err := readOSClipboard()
		if err != nil || strings.TrimSpace(text) == "" {
			dispatchNativeNotification("Bridge", "Clipboard has no text to send.")
			return
		}
		if _, err := a.engine.PushClipboard(context.Background(), dev.DeviceID, text, sourceApp); err != nil {
			dispatchNativeNotification("Bridge · Clipboard Failed", err.Error())
			return
		}
		dispatchNativeNotification("Bridge", "Clipboard sent to "+dev.Name)
	}()
}

func (a *App) ToggleClipboardPaused() bool {
	if a.engine == nil {
		return false
	}
	next := !a.engine.IsClipboardPaused()
	a.engine.SetClipboardPaused(next)
	return next
}

func (a *App) SelectDeviceAndShow(deviceID string) {
	a.showWindow()
	if a.ctx != nil && deviceID != "" {
		runtime.EventsEmit(a.ctx, "ui:select_device", deviceID)
	}
}

func (a *App) TrayMenuStateJSON() string {
	type trayPeer struct {
		DeviceID     string `json:"deviceId"`
		Name         string `json:"name"`
		Online       bool   `json:"online"`
		BatteryLevel *int   `json:"batteryLevel,omitempty"`
		Charging     *bool  `json:"charging,omitempty"`
	}
	type trayState struct {
		OnlineCount     int        `json:"onlineCount"`
		ClipboardPaused bool       `json:"clipboardPaused"`
		DefaultPeerName string     `json:"defaultPeerName"`
		Peers           []trayPeer `json:"peers"`
	}
	st := trayState{Peers: []trayPeer{}}
	if a.engine == nil {
		b, _ := json.Marshal(st)
		return string(b)
	}
	st.ClipboardPaused = a.engine.IsClipboardPaused()
	liveByID := make(map[string]bridge.DiscoveredPeer)
	for _, p := range a.engine.ListDiscoveredPeers() {
		liveByID[p.DeviceID] = p
	}
	trusted, _ := a.engine.ListTrustedDevices(false)
	for i, d := range trusted {
		live := liveByID[d.DeviceID]
		if live.Online {
			st.OnlineCount++
		}
		if i < 5 {
			st.Peers = append(st.Peers, trayPeer{
				DeviceID:     d.DeviceID,
				Name:         d.Name,
				Online:       live.Online,
				BatteryLevel: live.BatteryLevel,
				Charging:     live.Charging,
			})
		}
	}
	if def, ok := a.defaultTargetDevice(); ok {
		st.DefaultPeerName = def.Name
	}
	b, _ := json.Marshal(st)
	return string(b)
}
