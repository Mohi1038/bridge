//go:build !darwin && !windows

package main

import (
	"os"
	"path/filepath"
)

func shellIntegrationLabel() string {
	return "Desktop File Manager Action (Send with Bridge)"
}

func linuxDesktopFile() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "applications", "bridge-send.desktop"), nil
}

func isShellIntegrationInstalled() bool {
	p, err := linuxDesktopFile()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

func installShellIntegration() error {
	p, err := linuxDesktopFile()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	entry := "[Desktop Entry]\nType=Application\nName=Send with Bridge\nExec=\"" + exe + "\" --send %F\nNoDisplay=true\nMimeType=application/octet-stream;inode/directory;\n"
	return os.WriteFile(p, []byte(entry), 0o644)
}

func uninstallShellIntegration() error {
	p, err := linuxDesktopFile()
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
