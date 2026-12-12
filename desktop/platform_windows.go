//go:build windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"syscall"
)

func readOSClipboard() (string, string, error) {
	cmd := exec.Command("powershell", "-NoProfile", "-Command", "Get-Clipboard -Raw")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return "", "", err
	}
	return string(out), "", nil
}

func writeOSClipboard(text string) error {
	cmd := exec.Command("powershell", "-NoProfile", "-Command", "[Console]::In.ReadToEnd() | Set-Clipboard")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Stdin = bytes.NewBufferString(text)
	return cmd.Run()
}

func configureLaunchAtStartup(enabled bool) error {
	const key = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	if !enabled {
		cmd := exec.Command("reg", "delete", key, "/v", "Bridge", "/f")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_ = cmd.Run()
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command("reg", "add", key, "/v", "Bridge", "/t", "REG_SZ", "/d", `"`+exe+`"`, "/f")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}
