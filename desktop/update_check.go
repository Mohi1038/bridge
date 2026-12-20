package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	appVersion           = "0.2.2"
	latestReleaseAPI     = "https://api.github.com/repos/Mohi1038/bridge/releases/latest"
	canonicalReleasesURL = "https://github.com/Mohi1038/bridge/releases/latest"
	releasesPrefix       = "https://github.com/Mohi1038/bridge/releases"
)

// UpdateCheckResult describes the outcome of an explicit, user-triggered GitHub release check.
type UpdateCheckResult struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseURL      string `json:"releaseUrl"`
	PublishedAt     string `json:"publishedAt"`
}

func parseSemver(raw string) ([3]int, bool) {
	var out [3]int
	clean := strings.TrimSpace(raw)
	clean = strings.TrimPrefix(clean, "v")
	clean = strings.TrimPrefix(clean, "V")
	if idx := strings.IndexAny(clean, "-+"); idx >= 0 {
		clean = clean[:idx]
	}
	parts := strings.Split(clean, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func isNewerVersion(current, latest string) bool {
	cur, okCur := parseSemver(current)
	lat, okLat := parseSemver(latest)
	if !okCur || !okLat {
		return false
	}
	for i := 0; i < 3; i++ {
		if lat[i] != cur[i] {
			return lat[i] > cur[i]
		}
	}
	return false
}

func safeReleaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, releasesPrefix) {
		return trimmed
	}
	return canonicalReleasesURL
}

func checkLatestGitHubRelease(ctx context.Context, endpoint, currentVersion string) (UpdateCheckResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return UpdateCheckResult{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Bridge-Desktop/"+currentVersion)

	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return UpdateCheckResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return UpdateCheckResult{}, fmt.Errorf("update check returned HTTP %d", resp.StatusCode)
	}

	var payload struct {
		TagName     string `json:"tag_name"`
		HTMLURL     string `json:"html_url"`
		PublishedAt string `json:"published_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&payload); err != nil {
		return UpdateCheckResult{}, fmt.Errorf("parse release response: %w", err)
	}

	latest := strings.TrimPrefix(strings.TrimSpace(payload.TagName), "v")
	return UpdateCheckResult{
		CurrentVersion:  currentVersion,
		LatestVersion:   latest,
		UpdateAvailable: isNewerVersion(currentVersion, payload.TagName),
		ReleaseURL:      safeReleaseURL(payload.HTMLURL),
		PublishedAt:     payload.PublishedAt,
	}, nil
}
