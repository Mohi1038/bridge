//go:build !darwin && !windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
)

func readOSClipboard() (string, string, error) {
	if _, err := exec.LookPath("wl-paste"); err == nil {
		out, err := exec.Command("wl-paste", "--no-newline").Output()
		if err == nil {
			return string(out), "", nil
		}
	}
	out, err := exec.Command("xclip", "-o", "-selection", "clipboard").Output()
	if err != nil {
		return "", "", err
	}
	return string(out), "", nil
}

func writeOSClipboard(text string) error {
	if _, err := exec.LookPath("wl-copy"); err == nil {
		cmd := exec.Command("wl-copy")
		cmd.Stdin = bytes.NewBufferString(text)
		return cmd.Run()
	}
	cmd := exec.Command("xclip", "-i", "-selection", "clipboard")
	cmd.Stdin = bytes.NewBufferString(text)
	return cmd.Run()
}

func readLocalBattery() (int, bool, bool) {
	return 0, false, false
}

func readOSClipboardImage() ([]byte, string, error) {
	return nil, "", nil
}

func writeOSClipboardImage(_ []byte) error {
	return nil
}

func configureLaunchAtStartup(enabled bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".config", "autostart")
	desktopFile := filepath.Join(dir, "bridge.desktop")
	if !enabled {
		_ = os.Remove(desktopFile)
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	content := "[Desktop Entry]\nType=Application\nName=Bridge\nExec=" + exe + "\nX-GNOME-Autostart-enabled=true\n"
	return os.WriteFile(desktopFile, []byte(content), 0o644)
}
