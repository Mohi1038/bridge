//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
)

func shellIntegrationLabel() string {
	return "Windows Explorer Right-Click Menu (Send with Bridge)"
}

func isShellIntegrationInstalled() bool {
	return exec.Command("reg.exe", "query", `HKCU\Software\Classes\*\shell\SendWithBridge`).Run() == nil
}

func installShellIntegration() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmdVal := fmt.Sprintf(`"%s" --send "%%1"`, exe)
	keys := []string{
		`HKCU\Software\Classes\*\shell\SendWithBridge`,
		`HKCU\Software\Classes\Directory\shell\SendWithBridge`,
	}
	for _, k := range keys {
		if err := exec.Command("reg.exe", "add", k, "/ve", "/d", "Send with Bridge", "/f").Run(); err != nil {
			return err
		}
		if err := exec.Command("reg.exe", "add", k, "/v", "Icon", "/d", exe, "/f").Run(); err != nil {
			return err
		}
		if err := exec.Command("reg.exe", "add", k+`\command`, "/ve", "/d", cmdVal, "/f").Run(); err != nil {
			return err
		}
	}
	return nil
}

func uninstallShellIntegration() error {
	_ = exec.Command("reg.exe", "delete", `HKCU\Software\Classes\*\shell\SendWithBridge`, "/f").Run()
	_ = exec.Command("reg.exe", "delete", `HKCU\Software\Classes\Directory\shell\SendWithBridge`, "/f").Run()
	return nil
}
