package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"github.com/bridge-connect/bridge/core/pkg/bridge"
)

// ClipboardWatcher monitors the OS clipboard when opt-in sync is active,
// detects the active source application where supported, and writes incoming
// remote clipboard items back to the OS clipboard without echo loops.
type ClipboardWatcher struct {
	mu         sync.Mutex
	engine     *bridge.Engine
	lastHash   string
	wasEnabled bool
	stopCancel context.CancelFunc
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
		if ev.Type != "clipboard:received" {
			return
		}
		entry, ok := ev.Payload.(bridge.ClipboardEntry)
		if !ok || strings.TrimSpace(entry.Content) == "" {
			return
		}
		w.mu.Lock()
		w.lastHash = hashString(entry.Content)
		w.mu.Unlock()
		_ = writeOSClipboard(entry.Content)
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
			if err != nil || strings.TrimSpace(text) == "" {
				w.mu.Lock()
				w.wasEnabled = true
				w.mu.Unlock()
				continue
			}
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
			if !changed {
				continue
			}
			_, _, _ = w.engine.BroadcastClipboard(ctx, text, sourceApp)
		}
	}
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
