package bridge

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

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
