//go:build darwin

package main

/*
#cgo LDFLAGS: -framework AppKit -framework Cocoa
void bridgeTrayStart(void);
void bridgeTrayStop(void);
*/
import "C"

var trayApp *App

func startSystemTray(app *App) {
	trayApp = app
	C.bridgeTrayStart()
}

func stopSystemTray() {
	C.bridgeTrayStop()
	trayApp = nil
}

//export BridgeTrayAction
func BridgeTrayAction(action C.int) {
	if trayApp == nil {
		return
	}
	switch action {
	case 1:
		trayApp.showWindow()
	case 2:
		trayApp.QuitApp()
	}
}
