package clipboard

import (
	"testing"

	"github.com/bridge-connect/bridge/core/internal/storage"
)

func TestSensitiveContentGuard(t *testing.T) {
	cases := []struct {
		name      string
		content   string
		sourceApp string
		blocked   bool
	}{
		{"plain text", "Meet at 4pm near the main entrance", "Notes", false},
		{"url", "https://github.com/bridge-connect/bridge", "Safari", false},
		{"code snippet", "func hello() {\n\tprintln(\"hi\")\n}", "VS Code", false},
		{"openai key", "export KEY=sk-proj1234567890abcdef123456", "Terminal", true},
		{"github pat", "ghp_1234567890abcdefghijklmnopqrstuv", "Terminal", true},
		{"jwt", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTYifQ.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c", "Chrome", true},
		{"private key", "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----", "iTerm2", true},
		{"otp message", "Your verification code is 492817 for login", "Messages", true},
		{"excluded app", "my-normal-looking-note", "1Password", true},
	}

	for _, tc := range cases {
		res := CheckSensitivity(tc.content, tc.sourceApp, nil)
		if res.Blocked != tc.blocked {
			t.Errorf("%s: got blocked=%v (%s), want %v", tc.name, res.Blocked, res.Reason, tc.blocked)
		}
	}
}

func TestLoopPreventionAndOptIn(t *testing.T) {
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	mgr := NewManager(store)
	cfg := storage.Settings{ClipboardSync: false}
	if ok, _ := mgr.ShouldBroadcastLocal("hello", "Notes", cfg); ok {
		t.Fatalf("expected opt-in disabled to block broadcast")
	}

	cfg.ClipboardSync = true
	if _, err := mgr.RecordRemoteAndStore("peer1", "Android", "synced text"); err != nil {
		t.Fatal(err)
	}
	if ok, reason := mgr.ShouldBroadcastLocal("synced text", "Notes", cfg); ok {
		t.Fatalf("expected loop prevention to block echoing recently received content")
	} else if reason == "" {
		t.Fatalf("expected reason for loop prevention")
	}

	if ok, reason := mgr.ShouldBroadcastLocal("fresh local text", "Notes", cfg); !ok {
		t.Fatalf("expected fresh text to broadcast, blocked: %s", reason)
	}
}
