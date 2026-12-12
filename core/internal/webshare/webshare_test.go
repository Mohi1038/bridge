package webshare

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bridge-connect/bridge/core/internal/inbox"
	"github.com/bridge-connect/bridge/core/internal/storage"
)

func TestWebSharePINDownloadLimitRevokeAndBrowserReceiver(t *testing.T) {
	dataDir := t.TempDir()
	dlDir := t.TempDir()
	srcDir := t.TempDir()

	store, err := storage.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	inboxSvc := inbox.NewService(store)
	svc := NewService(store, inboxSvc, func() storage.Settings {
		return storage.Settings{
			DeviceName:     "MacBook Test",
			DownloadDir:    dlDir,
			ConflictPolicy: storage.ConflictRename,
		}
	}, nil, "127.0.0.1")
	defer svc.Stop()

	payload := []byte("confidential project architecture v2")
	sampleFile := filepath.Join(srcDir, "architecture.txt")
	if err := os.WriteFile(sampleFile, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Create a PIN-protected burn-after-reading (MaxUses=1) download link.
	link, err := svc.CreateLink(CreateShareInput{
		Mode:       ModeDownload,
		Paths:      []string{sampleFile},
		PIN:        "4829",
		TTLMinutes: 15,
		MaxUses:    1,
	})
	if err != nil {
		t.Fatalf("CreateLink download: %v", err)
	}
	if !link.HasPIN || len(link.Files) != 1 || link.URL == "" {
		t.Fatalf("unexpected link metadata: %+v", link)
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	// Direct file download without PIN cookie must return 401.
	resp, err := client.Get(link.URL + "/file/0")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without PIN cookie, got %d", resp.StatusCode)
	}

	// Submit correct PIN.
	resp, err = client.PostForm(link.URL+"/auth", url.Values{"pin": {"4829"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// First download succeeds and returns exact payload + attachment header.
	resp, err = client.Get(link.URL + "/file/0")
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("download mismatch: status=%d body=%q", resp.StatusCode, string(gotBytes))
	}
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("missing attachment Content-Disposition: %q", resp.Header.Get("Content-Disposition"))
	}

	// Second download must fail with 410 Gone because MaxUses == 1.
	resp, err = client.Get(link.URL + "/file/0")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone after MaxUses=1 reached, got %d", resp.StatusCode)
	}

	// 2. Create a Browser Receiver dropbox link and upload a file + note from a browser client.
	drop, err := svc.CreateLink(CreateShareInput{
		Mode:       ModeReceive,
		Title:      "iPhone Photo Drop",
		TTLMinutes: 15,
	})
	if err != nil {
		t.Fatalf("CreateLink receive: %v", err)
	}

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("files", "iphone-note.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte("Uploaded from Safari without installing Bridge"))
	_ = mw.Close()

	upReq, _ := http.NewRequest(http.MethodPost, drop.URL+"/upload", &mpBuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upResp, err := client.Do(upReq)
	if err != nil {
		t.Fatal(err)
	}
	upResp.Body.Close()
	if upResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK on browser upload, got %d", upResp.StatusCode)
	}

	// Verify file landed on disk and was ingested into Bridge Inbox with tag "browser-drop".
	savedBytes, err := os.ReadFile(filepath.Join(dlDir, "iphone-note.txt"))
	if err != nil || !strings.Contains(string(savedBytes), "Uploaded from Safari") {
		t.Fatalf("uploaded file missing or corrupt: err=%v data=%q", err, string(savedBytes))
	}

	items, err := inboxSvc.List(storage.InboxFilter{View: "all", Limit: 20})
	if err != nil || len(items) == 0 {
		t.Fatalf("expected inbox item from browser drop, got len=%d err=%v", len(items), err)
	}
	if !slices.Contains(items[0].Tags, "browser-drop") {
		t.Fatalf("expected browser-drop tag on %+v", items[0])
	}

	// Revoking the last active link shuts down the listener and serves 410/connection-closed.
	if err := svc.RevokeLink(drop.ID); err != nil {
		t.Fatal(err)
	}
	if svc.boundPort != 0 {
		t.Fatalf("expected on-demand listener to close when zero active links remain, port=%d", svc.boundPort)
	}
}
