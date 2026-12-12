//go:build windows

package main

import _ "embed"

//go:embed build/windows/icon.ico
var windowsTrayIcon []byte

func systemTrayIcon() []byte {
	return windowsTrayIcon
}
