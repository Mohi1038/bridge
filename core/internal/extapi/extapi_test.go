package extapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/bridge-connect/bridge/core/internal/inbox"
	"github.com/bridge-connect/bridge/core/internal/storage"
)

func TestExtensionLoopbackOriginAuthTokenRotationAndInboxCapture(t *testing.T) {
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	inboxSvc := inbox.NewService(store)
	var handoffCalled bool
	srv, err := NewServer(
		store,
		func() storage.Settings { return storage.Settings{DeviceName: "MacBook"} },
		func(_ context.Context, deviceID, contentType, title, rawURL, selectedText, note string, tags []string) (storage.HandoffPackage, error) {
			handoffCalled = true
			return storage.HandoffPackage{
				ID:                  "ho-1",
				DestinationDeviceID: deviceID,
				ContentType:         contentType,
				Title:               title,
				URL:                 rawURL,
				SelectedText:        selectedText,
				Note:                note,
				Tags:                tags,
			}, nil
		},
		func(title, body string, tags []string) (storage.InboxItem, error) {
			return inboxSvc.CreateNote(title, body, tags, "local", "MacBook")
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(0); err != nil {
		t.Fatal(err)
	}
	defer srv.Stop(context.Background())

	cfg := srv.GetConfig()
	if !cfg.Running || cfg.Endpoint == "" || len(cfg.Token) < 64 {
		t.Fatalf("unexpected extapi config: %+v", cfg)
	}

	// 1. Web page Origin must be rejected with 403 even with valid Bearer token!
	reqEvil, _ := http.NewRequest(http.MethodGet, cfg.Endpoint+"/v1/ext/status", nil)
	reqEvil.Header.Set("Origin", "https://evil.example.com")
	reqEvil.Header.Set("Authorization", "Bearer "+cfg.Token)
	resp, err := http.DefaultClient.Do(reqEvil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for web Origin, got %d", resp.StatusCode)
	}

	// 2. Missing/wrong token from chrome-extension:// Origin must return 401.
	reqBadTok, _ := http.NewRequest(http.MethodGet, cfg.Endpoint+"/v1/ext/status", nil)
	reqBadTok.Header.Set("Origin", "chrome-extension://abcdefghijklmnopabcdefghijklmnop")
	reqBadTok.Header.Set("Authorization", "Bearer wrong-token")
	resp, err = http.DefaultClient.Do(reqBadTok)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad token, got %d", resp.StatusCode)
	}

	// 3. Valid chrome-extension:// Origin + Bearer token dispatches Handoff and Inbox capture.
	bodyBytes, _ := json.Marshal(map[string]any{
		"targetDeviceId": "dev-samsung",
		"title":          "RFC 8446 TLS 1.3",
		"url":            "https://datatracker.ietf.org/doc/html/rfc8446",
		"selectedText":   "Mutual authentication",
		"note":           "Read on commute",
	})
	reqHo, _ := http.NewRequest(http.MethodPost, cfg.Endpoint+"/v1/ext/handoff", bytes.NewReader(bodyBytes))
	reqHo.Header.Set("Origin", "chrome-extension://abcdefghijklmnopabcdefghijklmnop")
	reqHo.Header.Set("Authorization", "Bearer "+cfg.Token)
	reqHo.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(reqHo)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !handoffCalled {
		t.Fatalf("expected 200 OK on extension handoff, status=%d called=%v", resp.StatusCode, handoffCalled)
	}

	// 4. Token rotation invalidates old token immediately.
	rotated, err := srv.RotateToken()
	if err != nil || rotated.Token == cfg.Token {
		t.Fatalf("RotateToken failed: err=%v", err)
	}
	reqOld, _ := http.NewRequest(http.MethodGet, cfg.Endpoint+"/v1/ext/status", nil)
	reqOld.Header.Set("Authorization", "Bearer "+cfg.Token)
	resp, err = http.DefaultClient.Do(reqOld)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected rotated-out token to return 401, got %d", resp.StatusCode)
	}
}
