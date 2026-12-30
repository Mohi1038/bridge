//go:build darwin

package main

/*
#cgo LDFLAGS: -framework AppKit -framework Cocoa
#include <stdlib.h>
void bridgeTrayStart(void);
void bridgeTrayStop(void);
void bridgeTrayUpdateMenu(const char *jsonState);
*/
import "C"
import (
	"encoding/json"
	"unsafe"
)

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
	case 3:
		trayApp.SendClipboardToDefaultPeer()
	case 4:
		trayApp.PickAndSendFilesToDefaultPeer()
	case 5:
		paused := trayApp.ToggleClipboardPaused()
		if paused {
			dispatchNativeNotification("Bridge", "Clipboard sync paused")
		} else {
			dispatchNativeNotification("Bridge", "Clipboard sync resumed")
		}
	}
}

//export BridgeTrayRefreshMenu
func BridgeTrayRefreshMenu() {
	if trayApp == nil {
		return
	}
	cJSON := C.CString(trayApp.TrayMenuStateJSON())
	defer C.free(unsafe.Pointer(cJSON))
	C.bridgeTrayUpdateMenu(cJSON)
}

//export BridgeTraySelectPeer
func BridgeTraySelectPeer(deviceID *C.char) {
	if trayApp == nil || deviceID == nil {
		return
	}
	trayApp.SelectDeviceAndShow(C.GoString(deviceID))
}

//export BridgeTrayDroppedFiles
func BridgeTrayDroppedFiles(jsonPaths *C.char) {
	if trayApp == nil || jsonPaths == nil {
		return
	}
	var paths []string
	if err := json.Unmarshal([]byte(C.GoString(jsonPaths)), &paths); err != nil || len(paths) == 0 {
		return
	}
	go trayApp.SendPathsToDefaultPeer(paths)
}
