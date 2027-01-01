//go:build darwin

package main

/*
#cgo LDFLAGS: -framework AppKit -framework Cocoa
#include <stdlib.h>
int bridgeReadClipboardImage(void **outData);
int bridgeWriteClipboardImage(const void *data, int length);
*/
import "C"
import (
	"bytes"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unsafe"
)

var pmsetBatteryRe = regexp.MustCompile(`(\d{1,3})%`)

func readLocalBattery() (int, bool, bool) {
	out, err := exec.Command("pmset", "-g", "batt").Output()
	if err != nil {
		return 0, false, false
	}
	text := string(out)
	m := pmsetBatteryRe.FindStringSubmatch(text)
	if len(m) < 2 {
		return 0, false, false
	}
	pct, err := strconv.Atoi(m[1])
	if err != nil || pct < 0 || pct > 100 {
		return 0, false, false
	}
	lower := strings.ToLower(text)
	charging := strings.Contains(lower, "ac power") || (strings.Contains(lower, "charging") && !strings.Contains(lower, "discharging"))
	return pct, charging, true
}

func readOSClipboard() (text string, sourceApp string, err error) {
	out, err := exec.Command("pbpaste").Output()
	if err != nil {
		return "", "", err
	}
	appOut, _ := exec.Command("osascript", "-e", `tell application "System Events" to get name of first application process whose frontmost is true`).Output()
	return string(out), strings.TrimSpace(string(appOut)), nil
}

func writeOSClipboard(text string) error {
	cmd := exec.Command("pbcopy")
	cmd.Stdin = bytes.NewBufferString(text)
	return cmd.Run()
}

func readOSClipboardImage() ([]byte, string, error) {
	var ptr unsafe.Pointer
	n := int(C.bridgeReadClipboardImage(&ptr))
	if n <= 0 || ptr == nil {
		return nil, "", nil
	}
	defer C.free(ptr)
	data := C.GoBytes(ptr, C.int(n))
	appOut, _ := exec.Command("osascript", "-e", `tell application "System Events" to get name of first application process whose frontmost is true`).Output()
	return data, strings.TrimSpace(string(appOut)), nil
}

func writeOSClipboardImage(pngBytes []byte) error {
	if len(pngBytes) == 0 {
		return nil
	}
	rc := int(C.bridgeWriteClipboardImage(unsafe.Pointer(&pngBytes[0]), C.int(len(pngBytes))))
	if rc != 0 {
		return os.ErrInvalid
	}
	return nil
}

func configureLaunchAtStartup(enabled bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	plistDir := filepath.Join(home, "Library", "LaunchAgents")
	plistPath := filepath.Join(plistDir, "dev.bridge.app.plist")
	if !enabled {
		_ = os.Remove(plistPath)
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(plistDir, 0o755); err != nil {
		return err
	}
	var escapedExe bytes.Buffer
	if err := xml.EscapeText(&escapedExe, []byte(exe)); err != nil {
		return err
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>dev.bridge.app</string>
  <key>ProgramArguments</key><array><string>` + escapedExe.String() + `</string></array>
  <key>RunAtLoad</key><true/>
</dict>
</plist>
`
	return os.WriteFile(plistPath, []byte(plist), 0o644)
}
