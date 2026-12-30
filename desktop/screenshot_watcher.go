package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/bridge-connect/bridge/core/pkg/bridge"
)

// ScreenshotWatcher monitors the OS screenshot directory when opt-in AutoSyncScreenshots
// is enabled and automatically sends newly captured screenshots to the first online paired device.
type ScreenshotWatcher struct {
	mu         sync.Mutex
	engine     *bridge.Engine
	stopCancel context.CancelFunc
	seen       map[string]int64
	pending    map[string]int64
	wasEnabled bool
}

func NewScreenshotWatcher(engine *bridge.Engine) *ScreenshotWatcher {
	return &ScreenshotWatcher{
		engine:  engine,
		seen:    make(map[string]int64),
		pending: make(map[string]int64),
	}
}

func (w *ScreenshotWatcher) Start(ctx context.Context) {
	subCtx, cancel := context.WithCancel(ctx)
	w.mu.Lock()
	w.stopCancel = cancel
	w.wasEnabled = false
	w.mu.Unlock()
	go w.loop(subCtx)
}

func (w *ScreenshotWatcher) Stop() {
	w.mu.Lock()
	cancel := w.stopCancel
	w.stopCancel = nil
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (w *ScreenshotWatcher) loop(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cfg := w.engine.GetSettings()
			if !cfg.AutoSyncScreenshots {
				w.mu.Lock()
				w.wasEnabled = false
				w.pending = make(map[string]int64)
				w.mu.Unlock()
				continue
			}

			dir := detectScreenshotDir()
			if dir == "" {
				continue
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}

			w.mu.Lock()
			firstSeed := !w.wasEnabled
			if firstSeed {
				w.wasEnabled = true
				w.seen = make(map[string]int64)
				w.pending = make(map[string]int64)
			}
			var readyPaths []string
			for _, ent := range entries {
				if ent.IsDir() {
					continue
				}
				name := ent.Name()
				if !isScreenshotFilename(name) {
					continue
				}
				full := filepath.Join(dir, name)
				info, err := ent.Info()
				if err != nil || info.Size() == 0 {
					continue
				}
				if firstSeed {
					w.seen[full] = info.Size()
					continue
				}
				if _, ok := w.seen[full]; ok {
					continue
				}
				prevSize, waiting := w.pending[full]
				if !waiting || prevSize != info.Size() {
					w.pending[full] = info.Size()
					continue
				}
				// Size stayed stable across two consecutive polls -> capture is finished.
				delete(w.pending, full)
				w.seen[full] = info.Size()
				readyPaths = append(readyPaths, full)
			}
			w.mu.Unlock()

			if len(readyPaths) == 0 {
				continue
			}
			targetID := w.pickOnlinePeer()
			if targetID == "" {
				continue
			}
			for _, p := range readyPaths {
				if _, err := w.engine.SendFiles(ctx, targetID, []string{p}); err == nil && !cfg.QuietMode {
					dispatchNativeNotification("Bridge · Screenshot Synced", filepath.Base(p))
				}
			}
		}
	}
}

func (w *ScreenshotWatcher) pickOnlinePeer() string {
	trusted, err := w.engine.ListTrustedDevices(false)
	if err != nil || len(trusted) == 0 {
		return ""
	}
	online := make(map[string]bool)
	for _, p := range w.engine.ListDiscoveredPeers() {
		if p.Online {
			online[p.DeviceID] = true
		}
	}
	for _, d := range trusted {
		if d.Favorite && online[d.DeviceID] {
			return d.DeviceID
		}
	}
	for _, d := range trusted {
		if online[d.DeviceID] {
			return d.DeviceID
		}
	}
	return ""
}

func detectScreenshotDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if goruntime.GOOS == "darwin" {
		if out, err := exec.Command("defaults", "read", "com.apple.screencapture", "location").Output(); err == nil {
			loc := strings.TrimSpace(string(out))
			if strings.HasPrefix(loc, "~/") {
				loc = filepath.Join(home, loc[2:])
			}
			if loc != "" {
				if fi, err := os.Stat(loc); err == nil && fi.IsDir() {
					return loc
				}
			}
		}
		return filepath.Join(home, "Desktop")
	}
	return filepath.Join(home, "Pictures", "Screenshots")
}

func isScreenshotFilename(name string) bool {
	lower := strings.ToLower(name)
	if !strings.HasSuffix(lower, ".png") && !strings.HasSuffix(lower, ".jpg") && !strings.HasSuffix(lower, ".jpeg") {
		return false
	}
	if goruntime.GOOS == "darwin" {
		return strings.HasPrefix(lower, "screenshot") || strings.HasPrefix(lower, "screen shot")
	}
	return true
}
