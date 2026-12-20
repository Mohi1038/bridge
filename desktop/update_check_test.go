package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		cur  string
		lat  string
		want bool
	}{
		{"0.2.2", "v0.2.3", true},
		{"0.2.2", "v0.2.2", false},
		{"0.2.2", "v0.2.1", false},
		{"0.2.2", "v0.3.0", true},
		{"0.2.2", "v1.0.0", true},
		{"0.2.2", "v0.2.3-rc1", true},
		{"0.2.2", "not-a-version", false},
		{"bad", "v0.2.3", false},
	}
	for _, tc := range cases {
		if got := isNewerVersion(tc.cur, tc.lat); got != tc.want {
			t.Fatalf("isNewerVersion(%q, %q) = %v, want %v", tc.cur, tc.lat, got, tc.want)
		}
	}
}

func TestCheckLatestGitHubRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"tag_name":     "v0.3.0",
			"html_url":     "https://github.com/Mohi1038/bridge/releases/tag/v0.3.0",
			"published_at": "2027-01-01T00:00:00Z",
		})
	}))
	defer srv.Close()

	res, err := checkLatestGitHubRelease(context.Background(), srv.URL, "0.2.2")
	if err != nil {
		t.Fatalf("checkLatestGitHubRelease failed: %v", err)
	}
	if !res.UpdateAvailable || res.LatestVersion != "0.3.0" || res.ReleaseURL != "https://github.com/Mohi1038/bridge/releases/tag/v0.3.0" {
		t.Fatalf("unexpected update result: %+v", res)
	}

	spoof := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"tag_name": "v0.2.2",
			"html_url": "https://evil.example/download",
		})
	}))
	defer spoof.Close()

	res2, err := checkLatestGitHubRelease(context.Background(), spoof.URL, "0.2.2")
	if err != nil {
		t.Fatalf("spoof check failed: %v", err)
	}
	if res2.UpdateAvailable || res2.ReleaseURL != canonicalReleasesURL {
		t.Fatalf("expected canonical URL fallback and no update, got %+v", res2)
	}
}
