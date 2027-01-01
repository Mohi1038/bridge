package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/bridge-connect/bridge/core/pkg/bridge"
)

// ClipboardWatcher monitors the OS clipboard when opt-in sync is active,
// detects the active source application where supported, and writes incoming
// remote clipboard items back to the OS clipboard without echo loops.
type ClipboardWatcher struct {
	mu            sync.Mutex
	engine        *bridge.Engine
	lastHash      string
	lastImageHash string
	wasEnabled    bool
	stopCancel    context.CancelFunc
}

func NewClipboardWatcher(engine *bridge.Engine) *ClipboardWatcher {
	return &ClipboardWatcher{engine: engine}
}

func (w *ClipboardWatcher) Start(ctx context.Context) {
	subCtx, cancel := context.WithCancel(ctx)
	w.mu.Lock()
	w.stopCancel = cancel
	w.wasEnabled = false
	w.mu.Unlock()

	if w.engine.GetSettings().ClipboardSync && !w.engine.IsClipboardPaused() {
		if initial, _, err := readOSClipboard(); err == nil && initial != "" {
			w.mu.Lock()
			w.lastHash = hashString(initial)
			w.wasEnabled = true
			w.mu.Unlock()
		}
	}

	w.engine.Subscribe(func(ev bridge.Event) {
		switch ev.Type {
		case "clipboard:image_received":
			m, ok := ev.Payload.(map[string]any)
			if !ok {
				return
			}
			imgPath, _ := m["path"].(string)
			if imgPath == "" {
				return
			}
			imgBytes, err := os.ReadFile(imgPath)
			if err != nil || len(imgBytes) == 0 {
				return
			}
			w.mu.Lock()
			w.lastImageHash = hashBytes(imgBytes)
			w.mu.Unlock()
			_ = writeOSClipboardImage(imgBytes)
		case "clipboard:received":
			entry, ok := ev.Payload.(bridge.ClipboardEntry)
			if !ok || entry.ContentType == "image" || strings.TrimSpace(entry.Content) == "" {
				return
			}
			w.mu.Lock()
			w.lastHash = hashString(entry.Content)
			w.mu.Unlock()
			_ = writeOSClipboard(entry.Content)
		}
	})

	go w.loop(subCtx)
}

func (w *ClipboardWatcher) Stop() {
	w.mu.Lock()
	cancel := w.stopCancel
	w.stopCancel = nil
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// WriteLocalWithoutBroadcast writes text (such as an auto-copied OTP) to the local OS clipboard
// while updating the echo-loop hash so it is never broadcast back to paired peers.
func (w *ClipboardWatcher) WriteLocalWithoutBroadcast(text string) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	w.mu.Lock()
	w.lastHash = hashString(text)
	w.mu.Unlock()
	return writeOSClipboard(text)
}

func (w *ClipboardWatcher) loop(ctx context.Context) {
	ticker := time.NewTicker(800 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cfg := w.engine.GetSettings()
			if !cfg.ClipboardSync || w.engine.IsClipboardPaused() {
				w.mu.Lock()
				w.wasEnabled = false
				w.mu.Unlock()
				continue
			}
			text, sourceApp, err := readOSClipboard()
			if err == nil && strings.TrimSpace(text) != "" {
				h := hashString(text)
				w.mu.Lock()
				if !w.wasEnabled {
					// Seed initial clipboard contents on transition to enabled without broadcasting them.
					w.wasEnabled = true
					w.lastHash = h
					w.mu.Unlock()
					continue
				}
				changed := h != w.lastHash
				if changed {
					w.lastHash = h
				}
				w.mu.Unlock()
				if changed {
					_, _, _ = w.engine.BroadcastClipboard(ctx, text, sourceApp)
					continue
				}
			} else {
				w.mu.Lock()
				w.wasEnabled = true
				w.mu.Unlock()
			}

			if imgBytes, imgApp, imgErr := readOSClipboardImage(); imgErr == nil && len(imgBytes) > 0 && len(imgBytes) <= 8*1024*1024 {
				ih := hashBytes(imgBytes)
				w.mu.Lock()
				changed := ih != w.lastImageHash
				if changed {
					w.lastImageHash = ih
				}
				w.mu.Unlock()
				if changed {
					_, _ = w.engine.BroadcastClipboardImage(ctx, imgBytes, "image/png", imgApp)
				}
			}
		}
	}
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
