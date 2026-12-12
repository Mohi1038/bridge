//go:build !windows

package main

func systemTrayIcon() []byte {
	return icon
}
