package bridge

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bridge-connect/bridge/core/internal/discovery"
	"github.com/bridge-connect/bridge/core/internal/relay"
	"github.com/bridge-connect/bridge/core/internal/storage"
	"github.com/bridge-connect/bridge/core/internal/transfer"
)

func TestEndToEndPairTransferInterruptResumeAndRevoke(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	macDownloads := filepath.Join(t.TempDir(), "downloads")
	androidDownloads := filepath.Join(t.TempDir(), "downloads")

	mac, err := NewEngine(Config{
		DataDir:     filepath.Join(t.TempDir(), "mac-data"),
		DownloadDir: macDownloads,
		DeviceName:  "MacBook Pro",
		OSName:      "darwin",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
		ChunkSize:   256 * 1024, // 256 KiB chunks to verify multi-chunk + resume
	})
	if err != nil {
		t.Fatalf("new mac engine: %v", err)
	}
	defer mac.Stop(ctx)

	android, err := NewEngine(Config{
		DataDir:     filepath.Join(t.TempDir(), "android-data"),
		DownloadDir: androidDownloads,
		DeviceName:  "Pixel 9",
		OSName:      "android",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
		ChunkSize:   256 * 1024,
	})
	if err != nil {
		t.Fatalf("new android engine: %v", err)
	}
	defer android.Stop(ctx)

	if err := mac.Start(ctx); err != nil {
		t.Fatalf("start mac: %v", err)
	}
	if err := android.Start(ctx); err != nil {
		t.Fatalf("start android: %v", err)
	}

	// Enable auto-accept & clipboard on Android for MacBook after pairing.
	qr, err := android.GenerateQR()
	if err != nil {
		t.Fatalf("generate qr: %v", err)
	}

	pairResp, err := mac.PairByQR(ctx, qr.URI)
	if err != nil {
		t.Fatalf("pair by QR: %v", err)
	}
	if pairResp.DeviceID != android.Identity().DeviceID || !pairResp.AutoApproved {
		t.Fatalf("unexpected pair response: %+v", pairResp)
	}

	// Replaying the exact same single-use QR URI must fail.
	if _, err := mac.PairByQR(ctx, qr.URI); err == nil {
		t.Fatalf("expected QR replay to be rejected")
	}

	// Grant auto-accept & clipboard permission on both ends.
	andCfg := android.GetSettings()
	andCfg.AutoAcceptTrusted = true
	andCfg.ClipboardSync = true
	if err := android.UpdateSettings(andCfg); err != nil {
		t.Fatal(err)
	}
	macPeers, _ := mac.ListTrustedDevices(false)
	if len(macPeers) != 1 {
		t.Fatalf("expected 1 trusted device on mac, got %d", len(macPeers))
	}
	macPeers[0].LastIP = "127.0.0.1"
	macPeers[0].Port = android.Identity().Port
	macPeers[0].AllowClipboard = true
	if err := mac.UpdateTrustedDevice(macPeers[0]); err != nil {
		t.Fatal(err)
	}
	andPeers, _ := android.ListTrustedDevices(false)
	if len(andPeers) != 1 {
		t.Fatalf("expected 1 trusted device on android, got %d", len(andPeers))
	}
	andPeers[0].AllowClipboard = true
	andPeers[0].AutoAccept = true
	if err := android.UpdateTrustedDevice(andPeers[0]); err != nil {
		t.Fatal(err)
	}

	// Create a 1.3 MiB random binary payload (6 chunks at 256 KiB).
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "large-artifact.bin")
	payload := make([]byte, 1300*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcFile, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	expectedHash, err := transfer.FileSHA256(srcFile)
	if err != nil {
		t.Fatal(err)
	}

	// Start transfer, pause briefly after start, then resume!
	tr, err := mac.SendFiles(ctx, android.Identity().DeviceID, []string{srcFile})
	if err != nil {
		t.Fatalf("SendFiles: %v", err)
	}

	time.Sleep(15 * time.Millisecond)
	_ = mac.PauseTransfer(tr.ID)
	time.Sleep(20 * time.Millisecond)
	if err := mac.ResumeTransfer(tr.ID); err != nil {
		t.Fatalf("ResumeTransfer: %v", err)
	}

	// Poll until completed.
	deadline := time.Now().Add(10 * time.Second)
	var finalTr *storage.TransferRecord
	for time.Now().Before(deadline) {
		finalTr, err = mac.GetTransfer(tr.ID)
		if err == nil && finalTr != nil && (finalTr.Status == storage.StatusCompleted || finalTr.Status == storage.StatusFailed) {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if finalTr == nil || finalTr.Status != storage.StatusCompleted {
		t.Fatalf("transfer did not complete: %+v", finalTr)
	}

	// Verify received file bytes and SHA-256 on Android's download folder.
	receivedPath := filepath.Join(androidDownloads, "large-artifact.bin")
	gotBytes, err := os.ReadFile(receivedPath)
	if err != nil {
		t.Fatalf("read received file: %v", err)
	}
	if !bytes.Equal(gotBytes, payload) {
		t.Fatalf("received file bytes do not match original")
	}
	gotHash, _ := transfer.FileSHA256(receivedPath)
	if gotHash != expectedHash {
		t.Fatalf("sha256 mismatch: got %s want %s", gotHash, expectedHash)
	}

	// Verify folder transfer preserves relative paths.
	nestedFolder := filepath.Join(srcDir, "project-bundle")
	if err := os.MkdirAll(filepath.Join(nestedFolder, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedFolder, "nested", "spec.md"), []byte("# Bridge Spec"), 0o644); err != nil {
		t.Fatal(err)
	}
	folderTr, err := mac.SendFiles(ctx, android.Identity().DeviceID, []string{nestedFolder})
	if err != nil {
		t.Fatalf("SendFiles folder: %v", err)
	}
	deadline = time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		fCur, _ := mac.GetTransfer(folderTr.ID)
		if fCur != nil && fCur.Status == storage.StatusCompleted {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	nestedDest := filepath.Join(androidDownloads, "project-bundle", "nested", "spec.md")
	nestedData, err := os.ReadFile(nestedDest)
	if err != nil || string(nestedData) != "# Bridge Spec" {
		t.Fatalf("folder structure not preserved: err=%v data=%q", err, string(nestedData))
	}

	// Verify clipboard push + history + sensitive block.
	if _, err := mac.PushClipboard(ctx, android.Identity().DeviceID, "https://bridge.local/docs", "Safari"); err != nil {
		t.Fatalf("PushClipboard failed: %v", err)
	}
	if _, err := mac.PushClipboard(ctx, android.Identity().DeviceID, "sk-proj1234567890abcdef123456", "Terminal"); err == nil {
		t.Fatalf("expected sensitive API token push to be blocked")
	}
	clipHist, err := android.ListClipboardHistory(10)
	if err != nil || len(clipHist) != 1 || clipHist[0].Content != "https://bridge.local/docs" {
		t.Fatalf("unexpected android clipboard history: %+v err=%v", clipHist, err)
	}

	// Verify device revocation blocks future mTLS transfers immediately.
	if err := android.RevokeDevice(mac.Identity().DeviceID); err != nil {
		t.Fatalf("RevokeDevice: %v", err)
	}
	if _, err := mac.SendText(ctx, android.Identity().DeviceID, "should fail after revoke"); err == nil {
		t.Fatalf("expected SendText to fail after device revocation")
	}
}

func TestEngineBroadcastClipboardAuditAndPendingApproval(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	rxDownloads := filepath.Join(t.TempDir(), "rx-downloads")
	tx, err := NewEngine(Config{
		DataDir:     filepath.Join(t.TempDir(), "tx-data"),
		DownloadDir: filepath.Join(t.TempDir(), "tx-downloads"),
		DeviceName:  "SenderMac",
		OSName:      "darwin",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
		ChunkSize:   64 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Stop(ctx)

	rx, err := NewEngine(Config{
		DataDir:     filepath.Join(t.TempDir(), "rx-data"),
		DownloadDir: rxDownloads,
		DeviceName:  "ReceiverPhone",
		OSName:      "android",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
		ChunkSize:   64 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Stop(ctx)

	if err := tx.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rx.Start(ctx); err != nil {
		t.Fatal(err)
	}

	qr, err := rx.GenerateQR()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.PairByQR(ctx, qr.URI); err != nil {
		t.Fatal(err)
	}

	// Set loopback address and enable clipboard sync, but keep AutoAccept=false on rx.
	txCfg := tx.GetSettings()
	txCfg.ClipboardSync = true
	if err := tx.UpdateSettings(txCfg); err != nil {
		t.Fatal(err)
	}
	rxCfg := rx.GetSettings()
	rxCfg.ClipboardSync = true
	rxCfg.AutoAcceptTrusted = false
	if err := rx.UpdateSettings(rxCfg); err != nil {
		t.Fatal(err)
	}

	txPeers, _ := tx.ListTrustedDevices(false)
	txPeers[0].LastIP = "127.0.0.1"
	txPeers[0].Port = rx.Identity().Port
	txPeers[0].AllowClipboard = true
	if err := tx.UpdateTrustedDevice(txPeers[0]); err != nil {
		t.Fatal(err)
	}
	rxPeers, _ := rx.ListTrustedDevices(false)
	rxPeers[0].LastIP = "127.0.0.1"
	rxPeers[0].Port = tx.Identity().Port
	rxPeers[0].AllowClipboard = true
	rxPeers[0].AutoAccept = false
	if err := rx.UpdateTrustedDevice(rxPeers[0]); err != nil {
		t.Fatal(err)
	}

	// Send file while rx AutoAccept is false -> rx stays pending_approval until user approves.
	srcFile := filepath.Join(t.TempDir(), "gated.txt")
	if err := os.WriteFile(srcFile, bytes.Repeat([]byte("bridge-approval-gate\n"), 200), 0o644); err != nil {
		t.Fatal(err)
	}
	tr, err := tx.SendFiles(ctx, rx.Identity().DeviceID, []string{srcFile})
	if err != nil {
		t.Fatalf("SendFiles: %v", err)
	}

	// Wait for rx to create pending_approval record.
	var rxTr *storage.TransferRecord
	waitDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(waitDeadline) {
		rxTr, err = rx.GetTransfer(tr.ID)
		if err == nil && rxTr != nil && rxTr.Status == storage.StatusPendingApproval {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if rxTr == nil || rxTr.Status != storage.StatusPendingApproval {
		t.Fatalf("expected receiver transfer to wait in pending_approval, got %+v err=%v", rxTr, err)
	}

	// Approve transfer on receiver and confirm completion.
	if _, err := rx.RespondIncomingTransfer(tr.ID, true, storage.ConflictRename); err != nil {
		t.Fatalf("RespondIncomingTransfer: %v", err)
	}
	doneDeadline := time.Now().Add(8 * time.Second)
	var finalTx *storage.TransferRecord
	for time.Now().Before(doneDeadline) {
		finalTx, _ = tx.GetTransfer(tr.ID)
		if finalTx != nil && finalTx.Status == storage.StatusCompleted {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if finalTx == nil || finalTx.Status != storage.StatusCompleted {
		t.Fatalf("expected gated transfer to complete after approval, got %+v", finalTx)
	}

	// BroadcastClipboard delivers safe content and skips excluded apps / sensitive secrets.
	sent, skipReason, err := tx.BroadcastClipboard(ctx, "hello from automated watcher", "Notes")
	if err != nil || skipReason != "" || len(sent) != 1 {
		t.Fatalf("unexpected BroadcastClipboard result: sent=%d reason=%q err=%v", len(sent), skipReason, err)
	}
	rxClip, err := rx.ListClipboardHistory(10)
	if err != nil || len(rxClip) != 1 || rxClip[0].Content != "hello from automated watcher" {
		t.Fatalf("receiver did not record broadcasted clipboard: %+v err=%v", rxClip, err)
	}
	_, excludedReason, _ := tx.BroadcastClipboard(ctx, "regular text in password manager", "1Password")
	if excludedReason == "" {
		t.Fatalf("expected clipboard from excluded app to be skipped")
	}

	logs, err := rx.ListAuditLogs(20)
	if err != nil || len(logs) == 0 {
		t.Fatalf("expected audit logs on receiver, got len=%d err=%v", len(logs), err)
	}

	// Verify Bridge Inbox automatically ingested both the completed file and synced clipboard.
	inboxItems, err := rx.ListInboxItems(storage.InboxFilter{View: "all"})
	if err != nil || len(inboxItems) < 2 {
		t.Fatalf("expected at least 2 ingested inbox items, got len=%d err=%v items=%+v", len(inboxItems), err, inboxItems)
	}
	// Verify SendText with auto-accept also flows cleanly into Inbox.
	rxCfg.AutoAcceptTrusted = true
	if err := rx.UpdateSettings(rxCfg); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.SendText(ctx, rx.Identity().DeviceID, "https://bridge.local/article"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	deadline := time.Now().Add(4 * time.Second)
	var urlInbox []storage.InboxItem
	for time.Now().Before(deadline) {
		urlInbox, _ = rx.ListInboxItems(storage.InboxFilter{View: "all", Kind: "url"})
		if len(urlInbox) >= 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(urlInbox) < 1 || urlInbox[0].Body != "https://bridge.local/article" {
		t.Fatalf("expected URL text transfer in Inbox, got %+v", urlInbox)
	}

	// Verify Handoff E2E transmission, unsafe URL rejection, SaveToInbox, and Universal Search (FTS5).
	if _, err := tx.SendHandoff(ctx, rx.Identity().DeviceID, "url", "Evil", "javascript:alert(1)", "", "", "", nil); err == nil {
		t.Fatalf("expected SendHandoff to block javascript: scheme")
	}
	sentPkg, err := tx.SendHandoff(ctx, rx.Identity().DeviceID, "url", "Continue Spec Review", "https://bridge.local/spec-v3", "FTS5 indexed search", "Finish desktop UI", "", []string{"spec"})
	if err != nil {
		t.Fatalf("SendHandoff: %v", err)
	}
	rxHandoffs, err := rx.ListHandoffs("active", 10)
	if err != nil || len(rxHandoffs) != 1 || rxHandoffs[0].Title != sentPkg.Title {
		t.Fatalf("expected received handoff on rx, got %+v err=%v", rxHandoffs, err)
	}
	if _, err := rx.SaveHandoffToInbox(rxHandoffs[0].ID); err != nil {
		t.Fatalf("SaveHandoffToInbox: %v", err)
	}
	ftsHits, err := rx.SearchUniversal(storage.SearchQuery{Query: "FTS5 indexed"})
	if err != nil || len(ftsHits) == 0 {
		t.Fatalf("expected Universal Search FTS5 hit, got len=%d err=%v", len(ftsHits), err)
	}

	// Verify local entity intelligence analyzes received document & text content cleanly.
	docHits, err := rx.SearchUniversal(storage.SearchQuery{Query: "bridge-approval-gate"})
	if err != nil || len(docHits) == 0 {
		t.Fatalf("expected extracted gated.txt body to be FTS5 searchable, got %+v err=%v", docHits, err)
	}
	if analysis, err := rx.AnalyzeInboxItem(urlInbox[0].ID); err != nil || len(analysis.URLs) == 0 {
		t.Fatalf("expected AnalyzeInboxItem to extract URL entity, got %+v err=%v", analysis, err)
	}

	// Verify Bridge Automation E2E rule execution (seeded templates + custom auto-tag on incoming handoff -> Inbox).
	tpls, err := rx.ListAutomationRules()
	if err != nil || len(tpls) < 4 {
		t.Fatalf("expected default automation templates seeded, got %d err=%v", len(tpls), err)
	}
	// Enable template "tpl-pin-links" or custom rule that auto-saves incoming Handoff to Inbox.
	if _, err := rx.SaveAutomationRule(storage.AutomationRule{
		Name:        "Save all received Handoffs",
		Enabled:     true,
		TriggerType: "handoff_received",
		ActionType:  "save_to_inbox",
	}); err != nil {
		t.Fatalf("SaveAutomationRule: %v", err)
	}
	if _, err := tx.SendHandoff(ctx, rx.Identity().DeviceID, "context", "Automated Context", "https://bridge.local/auto", "Selected text", "Auto note", "", []string{"auto"}); err != nil {
		t.Fatalf("SendHandoff automation test: %v", err)
	}
	autoRuns, err := rx.ListAutomationRuns(10)
	if err != nil || len(autoRuns) == 0 || autoRuns[0].Status != "success" {
		t.Fatalf("expected automation run success on handoff_received, got %+v err=%v", autoRuns, err)
	}
}

func TestEngineRestartRecoveryAndPortRebind(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	dataDir := filepath.Join(t.TempDir(), "engine-data")
	dlDir := filepath.Join(t.TempDir(), "engine-downloads")

	eng1, err := NewEngine(Config{
		DataDir:     dataDir,
		DownloadDir: dlDir,
		DeviceName:  "RestartNode",
		OSName:      "darwin",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := eng1.Start(ctx); err != nil {
		t.Fatal(err)
	}

	// Verify dynamic port rebind works when Port changes in UpdateSettings.
	cfg := eng1.GetSettings()
	oldPort := eng1.Identity().Port
	cfg.Port = oldPort + 1
	if cfg.Port > 65000 {
		cfg.Port = 53399
	}
	if err := eng1.UpdateSettings(cfg); err != nil {
		t.Fatalf("UpdateSettings dynamic port rebind: %v", err)
	}
	if eng1.Identity().Port != cfg.Port {
		t.Fatalf("expected rebound port %d, got %d (old=%d)", cfg.Port, eng1.Identity().Port, oldPort)
	}

	// Simulate an interrupted transfer persisted before process exit.
	if err := eng1.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateTransfer(storage.TransferRecord{
		ID:             "restart-tr-1",
		Direction:      "send",
		Kind:           "file",
		PeerDeviceID:   "peer-1",
		PeerName:       "Peer",
		Status:         storage.StatusInProgress,
		ConflictPolicy: storage.ConflictRename,
		TotalBytes:     4096,
		TotalFiles:     1,
	}); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()

	// Restarting Engine recovers in_progress transfers to paused/interrupted.
	eng2, err := NewEngine(Config{
		DataDir:     dataDir,
		DownloadDir: dlDir,
		DeviceName:  "RestartNode",
		OSName:      "darwin",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng2.Stop(ctx)
	if err := eng2.Start(ctx); err != nil {
		t.Fatal(err)
	}
	rec, err := eng2.GetTransfer("restart-tr-1")
	if err != nil || rec.Status != storage.StatusPaused {
		t.Fatalf("expected restarted transfer to transition to paused, got %+v err=%v", rec, err)
	}
}

func TestRemoteEncryptedRelayCrossNetworkFileAndHandoff(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	relaySrv := httptest.NewServer(relay.NewServer().Handler())
	defer relaySrv.Close()

	phoneDownloads := filepath.Join(t.TempDir(), "phone-dl")
	homeMac, err := NewEngine(Config{
		DataDir:     filepath.Join(t.TempDir(), "mac"),
		DownloadDir: filepath.Join(t.TempDir(), "mac-dl"),
		DeviceName:  "HomeMac",
		OSName:      "darwin",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
		ChunkSize:   128 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer homeMac.Stop(ctx)

	roamingPhone, err := NewEngine(Config{
		DataDir:     filepath.Join(t.TempDir(), "phone"),
		DownloadDir: phoneDownloads,
		DeviceName:  "RoamingPhone",
		OSName:      "android",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
		ChunkSize:   128 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer roamingPhone.Stop(ctx)

	if err := homeMac.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := roamingPhone.Start(ctx); err != nil {
		t.Fatal(err)
	}

	// Pair initially while on home LAN.
	qr, err := roamingPhone.GenerateQR()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := homeMac.PairByQR(ctx, qr.URI); err != nil {
		t.Fatal(err)
	}

	// Simulate roaming off LAN (erase direct IP on both peers) and opt into Zero-Knowledge Relay.
	macPeers, _ := homeMac.ListTrustedDevices(false)
	macPeers[0].LastIP = ""
	macPeers[0].Port = 0
	if err := homeMac.UpdateTrustedDevice(macPeers[0]); err != nil {
		t.Fatal(err)
	}
	phonePeers, _ := roamingPhone.ListTrustedDevices(false)
	phonePeers[0].LastIP = ""
	phonePeers[0].Port = 0
	phonePeers[0].AutoAccept = true
	if err := roamingPhone.UpdateTrustedDevice(phonePeers[0]); err != nil {
		t.Fatal(err)
	}

	macCfg := homeMac.GetSettings()
	macCfg.RemoteRelayEnabled = true
	macCfg.RelayServerURL = relaySrv.URL
	if err := homeMac.UpdateSettings(macCfg); err != nil {
		t.Fatal(err)
	}
	phoneCfg := roamingPhone.GetSettings()
	phoneCfg.RemoteRelayEnabled = true
	phoneCfg.RelayServerURL = relaySrv.URL
	phoneCfg.AutoAcceptTrusted = true
	if err := roamingPhone.UpdateSettings(phoneCfg); err != nil {
		t.Fatal(err)
	}

	// Wait until both peers register on the Relay Server and see each other via Relay presence.
	waitDeadline := time.Now().Add(5 * time.Second)
	var sawRelayPeer bool
	for time.Now().Before(waitDeadline) {
		if homeMac.GetRelayStatus().Connected && roamingPhone.GetRelayStatus().Connected {
			peers := homeMac.ListDiscoveredPeers()
			for _, p := range peers {
				if p.DeviceID == roamingPhone.Identity().DeviceID && p.Transport == "relay" && p.Online {
					sawRelayPeer = true
					break
				}
			}
		}
		if sawRelayPeer {
			break
		}
		time.Sleep(35 * time.Millisecond)
	}
	if !sawRelayPeer {
		t.Fatalf("expected RoamingPhone discovered online via relay; macStatus=%+v phoneStatus=%+v", homeMac.GetRelayStatus(), roamingPhone.GetRelayStatus())
	}

	// Send a multi-chunk 400 KiB file purely over the zero-knowledge mTLS 1.3 Relay tunnel!
	srcFile := filepath.Join(t.TempDir(), "remote-report.bin")
	payload := make([]byte, 400*1024)
	_, _ = rand.Read(payload)
	if err := os.WriteFile(srcFile, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	tr, err := homeMac.SendFiles(ctx, roamingPhone.Identity().DeviceID, []string{srcFile})
	if err != nil {
		t.Fatalf("SendFiles over relay: %v", err)
	}

	doneDeadline := time.Now().Add(10 * time.Second)
	var finalTr *storage.TransferRecord
	for time.Now().Before(doneDeadline) {
		finalTr, _ = homeMac.GetTransfer(tr.ID)
		if finalTr != nil && (finalTr.Status == storage.StatusCompleted || finalTr.Status == storage.StatusFailed) {
			break
		}
		time.Sleep(35 * time.Millisecond)
	}
	if finalTr == nil || finalTr.Status != storage.StatusCompleted {
		t.Fatalf("relay file transfer did not complete: %+v", finalTr)
	}
	gotBytes, err := os.ReadFile(filepath.Join(phoneDownloads, "remote-report.bin"))
	if err != nil || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("relayed file verification failed: err=%v", err)
	}

	// Send Handoff back from RoamingPhone -> HomeMac over Relay!
	if _, err := roamingPhone.SendHandoff(ctx, homeMac.Identity().DeviceID, "url", "Away Note", "https://bridge.local/remote", "", "Sent over zero-knowledge relay", "", nil); err != nil {
		t.Fatalf("SendHandoff over relay failed: %v", err)
	}
	macHandoffs, _ := homeMac.ListHandoffs("active", 10)
	if len(macHandoffs) != 1 || macHandoffs[0].Title != "Away Note" {
		t.Fatalf("expected relayed handoff on HomeMac, got %+v", macHandoffs)
	}
}

func TestRemoteApprovedFolderBrowseAndPullOverMTLS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	macShareRoot := t.TempDir()
	phoneDownloads := t.TempDir()
	if err := os.MkdirAll(filepath.Join(macShareRoot, "specs"), 0o755); err != nil {
		t.Fatal(err)
	}
	expectedData := []byte("Bridge Approved Remote Folder Pull Payload")
	if err := os.WriteFile(filepath.Join(macShareRoot, "specs", "roadmap.md"), expectedData, 0o600); err != nil {
		t.Fatal(err)
	}

	mac, err := NewEngine(Config{
		DataDir:     t.TempDir(),
		DownloadDir: t.TempDir(),
		DeviceName:  "MacBook Host",
		OSName:      "darwin",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mac.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer mac.Stop(context.Background())

	phone, err := NewEngine(Config{
		DataDir:     t.TempDir(),
		DownloadDir: phoneDownloads,
		DeviceName:  "Android Peer",
		OSName:      "android",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := phone.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer phone.Stop(context.Background())

	qr, err := mac.GenerateQR()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := phone.PairByQR(ctx, qr.URI); err != nil {
		t.Fatalf("pair by QR: %v", err)
	}

	// Default: zero approved folders exposed.
	roots0, err := phone.BrowsePeerRoots(ctx, mac.Identity().DeviceID)
	if err != nil || len(roots0) != 0 {
		t.Fatalf("expected 0 shared folders by default, got %+v err=%v", roots0, err)
	}

	approved, err := mac.AddApprovedFolder("Engineering Docs", macShareRoot, nil)
	if err != nil {
		t.Fatalf("AddApprovedFolder: %v", err)
	}

	roots, err := phone.BrowsePeerRoots(ctx, mac.Identity().DeviceID)
	if err != nil || len(roots) != 1 || roots[0].Name != "Engineering Docs" {
		t.Fatalf("unexpected remote roots: %+v err=%v", roots, err)
	}

	subListing, err := phone.BrowsePeerFolder(ctx, mac.Identity().DeviceID, approved.ID, "specs")
	if err != nil || len(subListing.Entries) != 1 || subListing.Entries[0].RelPath != "specs/roadmap.md" {
		t.Fatalf("unexpected sub-listing: %+v err=%v", subListing, err)
	}

	inboxItem, err := phone.PullPeerFile(ctx, mac.Identity().DeviceID, approved.ID, "specs/roadmap.md")
	if err != nil {
		t.Fatalf("PullPeerFile: %v", err)
	}
	pulledBytes, err := os.ReadFile(inboxItem.LocalPath)
	if err != nil || !bytes.Equal(pulledBytes, expectedData) {
		t.Fatalf("pulled file mismatch: err=%v got=%q", err, string(pulledBytes))
	}

	// Revoke folder and confirm peer can no longer pull.
	if err := mac.RemoveApprovedFolder(approved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := phone.PullPeerFile(ctx, mac.Identity().DeviceID, approved.ID, "specs/roadmap.md"); err == nil {
		t.Fatal("expected pull after folder revocation to fail")
	}
}

func TestSecurityHardeningPairCertTransferIDAndCommitApproval(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	rx, err := NewEngine(Config{
		DataDir:     filepath.Join(t.TempDir(), "rx-data"),
		DownloadDir: filepath.Join(t.TempDir(), "rx-downloads"),
		DeviceName:  "Receiver",
		OSName:      "darwin",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Stop(context.Background())
	if err := rx.Start(ctx); err != nil {
		t.Fatal(err)
	}

	tx, err := NewEngine(Config{
		DataDir:     filepath.Join(t.TempDir(), "tx-data"),
		DownloadDir: filepath.Join(t.TempDir(), "tx-downloads"),
		DeviceName:  "Sender",
		OSName:      "linux",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Stop(context.Background())
	if err := tx.Start(ctx); err != nil {
		t.Fatal(err)
	}

	// 1. Pairing WITHOUT a client TLS certificate must be rejected with 401.
	noCertClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:         tls.VersionTLS13,
				InsecureSkipVerify: true,
			},
		},
	}
	pairBody, _ := json.Marshal(map[string]any{
		"deviceId":     tx.Identity().DeviceID,
		"name":         "Fake",
		"os":           "linux",
		"publicKeyB64": tx.Identity().PublicKeyB64,
		"certSha256":   tx.Identity().CertSHA256,
		"nonce":        "abcd1234",
		"port":         53317,
	})
	resp, err := noCertClient.Post(fmt.Sprintf("https://%s/v1/pair/request", rx.Addr()), "application/json", bytes.NewReader(pairBody))
	if err != nil {
		t.Fatalf("pair request without client cert failed at transport: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for pairing without client TLS cert, got %d", resp.StatusCode)
	}

	// 2. Manual unpinned pairing must NOT immediately trust peer on initiator until SAS is confirmed.
	pairResp, err := tx.PairManual(ctx, rx.Addr(), "")
	if err != nil {
		t.Fatalf("PairManual: %v", err)
	}
	if pairResp.AutoApproved || pairResp.SessionID == "" {
		t.Fatalf("expected pending unapproved manual pairing session, got %+v", pairResp)
	}
	trustedBefore, _ := tx.ListTrustedDevices(false)
	if len(trustedBefore) != 0 {
		t.Fatalf("expected 0 trusted devices before SAS confirmation, got %d", len(trustedBefore))
	}
	if _, err := tx.ConfirmPendingPairing(pairResp.SessionID); err != nil {
		t.Fatalf("ConfirmPendingPairing on initiator: %v", err)
	}
	// Confirm responder side as well so mTLS transfers are permitted.
	rxPending := rx.ListPendingPairings()
	if len(rxPending) != 1 {
		t.Fatalf("expected 1 pending pairing on responder, got %d", len(rxPending))
	}
	if _, err := rx.ConfirmPendingPairing(rxPending[0].SessionID); err != nil {
		t.Fatalf("ConfirmPendingPairing on responder: %v", err)
	}

	// Build an mTLS client for tx -> rx.
	txClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: tx.identity.ClientTLSConfig(rx.Identity().DeviceID, rx.Identity().CertSHA256),
		},
	}

	// 3. Traversal transferId must be rejected with 400.
	badInit, _ := json.Marshal(map[string]any{
		"transferId": "../escape",
		"kind":       "text",
		"items": []map[string]any{
			{"itemIndex": 0, "relPath": "note.txt", "sizeBytes": 5, "chunkSize": 1024, "textContent": "hello"},
		},
	})
	resp, err = txClient.Post(fmt.Sprintf("https://%s/v1/transfers/init", rx.Addr()), "application/json", bytes.NewReader(badInit))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal transferId, got %d", resp.StatusCode)
	}

	// 4. Text transfer pending approval MUST reject /commit with 409 Conflict.
	pendingID := "pending-text-123456"
	initBody, _ := json.Marshal(map[string]any{
		"transferId": pendingID,
		"kind":       "text",
		"items": []map[string]any{
			{"itemIndex": 0, "relPath": "note.txt", "sizeBytes": 5, "chunkSize": 1024, "textContent": "hello"},
		},
	})
	resp, err = txClient.Post(fmt.Sprintf("https://%s/v1/transfers/init", rx.Addr()), "application/json", bytes.NewReader(initBody))
	if err != nil {
		t.Fatal(err)
	}
	var initRes transfer.InitResponse
	if err := json.NewDecoder(resp.Body).Decode(&initRes); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()
	if initRes.Status != storage.StatusPendingApproval {
		t.Fatalf("expected pending_approval, got %s", initRes.Status)
	}
	resp, err = txClient.Post(fmt.Sprintf("https://%s/v1/transfers/%s/commit", rx.Addr(), pendingID), "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 when committing pending_approval transfer, got %d", resp.StatusCode)
	}
}

func TestTrustedPeerPresenceWithoutMDNS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	mac, err := NewEngine(Config{
		DataDir:     filepath.Join(t.TempDir(), "mac-data"),
		DownloadDir: filepath.Join(t.TempDir(), "mac-dl"),
		DeviceName:  "MacBook Pro",
		OSName:      "darwin",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
	})
	if err != nil {
		t.Fatalf("new mac engine: %v", err)
	}
	defer mac.Stop(ctx)

	phone, err := NewEngine(Config{
		DataDir:     filepath.Join(t.TempDir(), "phone-data"),
		DownloadDir: filepath.Join(t.TempDir(), "phone-dl"),
		DeviceName:  "Galaxy A14",
		OSName:      "android",
		ListenAddr:  "127.0.0.1:0",
		DisableMDNS: true,
	})
	if err != nil {
		t.Fatalf("new phone engine: %v", err)
	}
	defer phone.Stop(ctx)

	if err := mac.Start(ctx); err != nil {
		t.Fatalf("start mac: %v", err)
	}
	if err := phone.Start(ctx); err != nil {
		t.Fatalf("start phone: %v", err)
	}

	// Phone scans Mac's QR code with mDNS disabled on both ends.
	qr, err := mac.GenerateQR()
	if err != nil {
		t.Fatalf("generate qr: %v", err)
	}
	if _, err := phone.PairByQR(ctx, qr.URI); err != nil {
		t.Fatalf("phone pair by QR: %v", err)
	}

	// Both sides must immediately mark each other online without mDNS.
	phoneID := phone.Identity().DeviceID
	macID := mac.Identity().DeviceID

	checkOnline := func(eng *Engine, wantID string) bool {
		for _, p := range eng.ListDiscoveredPeers() {
			if p.DeviceID == wantID && p.Online {
				return true
			}
		}
		return false
	}
	if !checkOnline(mac, phoneID) {
		t.Fatalf("expected mac to immediately report phone %s online after QR pair", phoneID[:12])
	}
	if !checkOnline(phone, macID) {
		t.Fatalf("expected phone to immediately report mac %s online after QR pair", macID[:12])
	}

	// Insert a stale duplicate trusted device sharing phone's exact LastIP:Port.
	staleID := "000000000000000000000000000000000000000000000000000000000000dead"
	if err := mac.UpdateTrustedDevice(storage.TrustedDevice{
		DeviceID:   staleID,
		Name:       "Galaxy A14 (stale)",
		OS:         "android",
		LastIP:     "127.0.0.1",
		Port:       phone.Identity().Port,
		PairedAt:   time.Now().UnixMilli() - 60_000,
		LastSeenAt: time.Now().UnixMilli() - 60_000,
	}); err != nil {
		t.Fatalf("insert stale device: %v", err)
	}

	// Simulate fresh restart with an empty discovery cache, then run direct trusted-peer probing.
	freshDisc := discovery.NewService(mac.identity, mac.GetSettings().DeviceName, mac.cfg.OSName, mac.node.Port(), nil)
	mac.mu.Lock()
	mac.discovery = freshDisc
	mac.mu.Unlock()

	mac.probeTrustedPeers(ctx)

	if !checkOnline(mac, phoneID) {
		t.Fatalf("expected probeTrustedPeers to mark live phone %s online", phoneID[:12])
	}
	if checkOnline(mac, staleID) {
		t.Fatalf("expected stale duplicate device %s to remain offline after verified TLS probe", staleID[:12])
	}
}

func TestStreamingParallelTransferAndCommitDigestVerification(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	mac, err := NewEngine(Config{
		DataDir:     filepath.Join(t.TempDir(), "mac-data"),
		DownloadDir: filepath.Join(t.TempDir(), "mac-dl"),
		DeviceName:  "MacSender",
		OSName:      "darwin",
		ListenAddr:  "127.0.0.1:0",
		ChunkSize:   64 * 1024,
		DisableMDNS: true,
	})
	if err != nil {
		t.Fatalf("new mac: %v", err)
	}
	defer mac.Stop(ctx)

	rxDir := filepath.Join(t.TempDir(), "rx-dl")
	rx, err := NewEngine(Config{
		DataDir:     filepath.Join(t.TempDir(), "rx-data"),
		DownloadDir: rxDir,
		DeviceName:  "LinuxReceiver",
		OSName:      "linux",
		ListenAddr:  "127.0.0.1:0",
		ChunkSize:   64 * 1024,
		DisableMDNS: true,
	})
	if err != nil {
		t.Fatalf("new rx: %v", err)
	}
	defer rx.Stop(ctx)

	if err := mac.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rx.Start(ctx); err != nil {
		t.Fatal(err)
	}
	qr, err := rx.GenerateQR()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mac.PairByQR(ctx, qr.URI); err != nil {
		t.Fatal(err)
	}
	rxCfg := rx.GetSettings()
	rxCfg.AutoAcceptTrusted = true
	if err := rx.UpdateSettings(rxCfg); err != nil {
		t.Fatal(err)
	}

	// Build a 6-chunk binary payload (> 4 workers so parallel scheduling exercises queues).
	payload := bytes.Repeat([]byte("BRIDGE-PARALLEL-CHUNK-0123456789"), 12*1024) // 384 KiB
	srcPath := filepath.Join(t.TempDir(), "parallel.bin")
	if err := os.WriteFile(srcPath, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	expectedSHA := transfer.HashBytes(payload)

	tr, err := mac.SendFiles(ctx, rx.Identity().DeviceID, []string{srcPath})
	if err != nil {
		t.Fatalf("SendFiles: %v", err)
	}
	if tr.Items[0].SHA256Expected != "" {
		t.Fatalf("expected empty manifest sha256 for streaming fast-start, got %s", tr.Items[0].SHA256Expected)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		list, _ := mac.ListTransfers("", 10)
		var cur *TransferRecord
		for i := range list {
			if list[i].ID == tr.ID {
				cur = &list[i]
				break
			}
		}
		if cur != nil && cur.Status == storage.StatusCompleted {
			break
		}
		if cur != nil && cur.Status == storage.StatusFailed {
			t.Fatalf("streaming transfer failed: %s", cur.ErrorMsg)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for streaming transfer completion")
		}
		time.Sleep(50 * time.Millisecond)
	}
	gotBytes, err := os.ReadFile(filepath.Join(rxDir, "parallel.bin"))
	if err != nil {
		t.Fatalf("read received file: %v", err)
	}
	if transfer.HashBytes(gotBytes) != expectedSHA {
		t.Fatalf("received file SHA-256 mismatch")
	}

	// Tampered commit digest must be rejected with HTTP 422.
	txClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: mac.identity.ClientTLSConfig(rx.Identity().DeviceID, ""),
		},
	}
	badTransferID := "11111111-2222-3333-4444-555555555555"
	badData := []byte("hello streaming integrity")
	initPayload, _ := json.Marshal(transfer.InitRequest{
		TransferID:     badTransferID,
		SenderDeviceID: mac.Identity().DeviceID,
		SenderName:     "MacSender",
		Kind:           "file",
		Items: []transfer.ItemManifest{
			{
				ItemIndex:      0,
				RelPath:        "tampered.txt",
				SizeBytes:      int64(len(badData)),
				SHA256Expected: "",
				ChunkSize:      64 * 1024,
				TotalChunks:    1,
			},
		},
	})
	resp, err := txClient.Post(fmt.Sprintf("https://%s/v1/transfers/init", rx.Addr()), "application/json", bytes.NewReader(initPayload))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	putReq, _ := http.NewRequest(http.MethodPut, fmt.Sprintf("https://%s/v1/transfers/%s/chunks/0/0", rx.Addr(), badTransferID), bytes.NewReader(badData))
	putReq.Header.Set("X-Chunk-SHA256", transfer.HashBytes(badData))
	resp, err = txClient.Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	tamperedCommit, _ := json.Marshal(transfer.CommitRequest{
		ItemDigests: []transfer.CommitItemDigest{
			{ItemIndex: 0, SHA256: strings.Repeat("0", 64)},
		},
	})
	resp, err = txClient.Post(fmt.Sprintf("https://%s/v1/transfers/%s/commit", rx.Addr(), badTransferID), "application/json", bytes.NewReader(tamperedCommit))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on tampered commit digest, got %d", resp.StatusCode)
	}
}
