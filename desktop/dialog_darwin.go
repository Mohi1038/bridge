//go:build darwin

package main

/*
#cgo LDFLAGS: -framework AppKit -framework Cocoa
#include <stdlib.h>
char* bridgeOpenNativePanel(const char* title, int allowFiles, int allowDirs, int allowMultiple);
*/
import "C"

import (
	"context"
	"encoding/json"
	"sync"
	"unsafe"
)

var nativeDialogMu sync.Mutex

func runNativeOpenPanel(title string, allowFiles, allowDirs, allowMultiple bool) ([]string, error) {
	nativeDialogMu.Lock()
	defer nativeDialogMu.Unlock()

	cTitle := C.CString(title)
	defer C.free(unsafe.Pointer(cTitle))

	var f, d, m C.int
	if allowFiles {
		f = 1
	}
	if allowDirs {
		d = 1
	}
	if allowMultiple {
		m = 1
	}

	cJSON := C.bridgeOpenNativePanel(cTitle, f, d, m)
	if cJSON == nil {
		return nil, nil
	}
	defer C.free(unsafe.Pointer(cJSON))

	raw := C.GoString(cJSON)
	var paths []string
	if err := json.Unmarshal([]byte(raw), &paths); err != nil {
		return nil, err
	}
	return paths, nil
}

func openNativeFilesDialog(_ context.Context, title string) ([]string, error) {
	return runNativeOpenPanel(title, true, false, true)
}

func openNativeDirectoryDialog(_ context.Context, title string) (string, error) {
	paths, err := runNativeOpenPanel(title, false, true, false)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}
