package main

import (
	"context"
	"log"
	"os/exec"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/bridge-connect/bridge/core/pkg/bridge"
)

func (a *App) maybeNotifyDesktopEvent(ev bridge.Event) {
	if a.engine == nil {
		return
	}
	cfg := a.engine.GetSettings()
	if ev.Type == "notification:received" {
		if notif, ok := asMirroredNotification(ev.Payload); ok {
			if notif.OTPCode != "" && cfg.AutoCopyOTP {
				if a.clipWatcher != nil {
					_ = a.clipWatcher.WriteLocalWithoutBroadcast(notif.OTPCode)
				} else {
					_ = writeOSClipboard(notif.OTPCode)
				}
				if !cfg.QuietMode {
					dispatchNativeNotification("Bridge · OTP Copied ("+notif.OTPCode+")", notif.AppName+": "+notif.Title)
				}
				return
			}
			if !cfg.QuietMode {
				body := strings.TrimSpace(notif.Title)
				if notif.Body != "" {
					if body != "" {
						body += " — " + notif.Body
					} else {
						body = notif.Body
					}
				}
				dispatchNativeNotification(notif.AppName+" · "+notif.PeerName, body)
			}
		}
		return
	}
	if cfg.QuietMode {
		return
	}
	switch ev.Type {
	case "transfer:incoming_approval":
		if tr, ok := asTransferRecord(ev.Payload); ok && tr.Direction == "receive" {
			dispatchNativeNotification("Bridge · Approval Needed", tr.PeerName+" wants to send files")
		}
	case "transfer:updated":
		if tr, ok := asTransferRecord(ev.Payload); ok && tr.Direction == "receive" && tr.Status == "completed" {
			dispatchNativeNotification("Bridge · Transfer Complete", "Received files from "+tr.PeerName)
		}
	case "handoff:received":
		if pkg, ok := ev.Payload.(bridge.HandoffPackage); ok {
			dispatchNativeNotification("Bridge Handoff", pkg.Title+" · from "+pkg.SourceDeviceName)
		} else if pkgPtr, ok := ev.Payload.(*bridge.HandoffPackage); ok && pkgPtr != nil {
			dispatchNativeNotification("Bridge Handoff", pkgPtr.Title+" · from "+pkgPtr.SourceDeviceName)
		}
	case "webshare:received":
		if m, ok := ev.Payload.(map[string]any); ok {
			if title, _ := m["title"].(string); title != "" {
				dispatchNativeNotification("Bridge · Browser Drop", title)
			}
		}
	case "device:ping":
		if m, ok := ev.Payload.(map[string]string); ok {
			peerName := m["peerName"]
			if peerName == "" {
				peerName = "Paired device"
			}
			dispatchNativeNotification("Bridge · Ping", "Ping received from "+peerName)
			if goruntime.GOOS == "darwin" {
				go func() {
					_ = exec.Command("afplay", "/System/Library/Sounds/Glass.aiff").Start()
				}()
			}
		}
	}
}

func asMirroredNotification(payload any) (bridge.MirroredNotification, bool) {
	if n, ok := payload.(bridge.MirroredNotification); ok {
		return n, true
	}
	if nPtr, ok := payload.(*bridge.MirroredNotification); ok && nPtr != nil {
		return *nPtr, true
	}
	return bridge.MirroredNotification{}, false
}

func asTransferRecord(payload any) (bridge.TransferRecord, bool) {
	if tr, ok := payload.(bridge.TransferRecord); ok {
		return tr, true
	}
	if trPtr, ok := payload.(*bridge.TransferRecord); ok && trPtr != nil {
		return *trPtr, true
	}
	return bridge.TransferRecord{}, false
}

// dispatchNativeNotification sends a native OS notification safely without shell interpolation.
func dispatchNativeNotification(title, body string) {
	cleanTitle := strings.TrimSpace(title)
	cleanBody := strings.TrimSpace(body)
	if cleanTitle == "" || cleanBody == "" {
		return
	}
	if len(cleanBody) > 180 {
		cleanBody = cleanBody[:180] + "…"
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()

		switch goruntime.GOOS {
		case "darwin":
			err := exec.CommandContext(
				ctx,
				"osascript",
				"-e", "on run argv",
				"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
				"-e", "end run",
				"--",
				cleanTitle,
				cleanBody,
			).Run()
			if err != nil {
				log.Printf("Bridge macOS notification failed: %v", err)
			}
		case "linux":
			if err := exec.CommandContext(ctx, "notify-send", "--app-name=Bridge", "--", cleanTitle, cleanBody).Run(); err != nil {
				log.Printf("Bridge Linux notification failed: %v", err)
			}
		case "windows":
			dispatchWindowsToast(cleanTitle, cleanBody)
		}
	}()
}
