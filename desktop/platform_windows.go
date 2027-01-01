//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	cfUnicodeText    = 13
	gmemMoveable     = 0x0002
	maxClipboardUTF16 = 1 << 20 // 1M UTF-16 code units (~2 MiB cap)
)

var (
	winUser32                      = syscall.NewLazyDLL("user32.dll")
	winKernel32                    = syscall.NewLazyDLL("kernel32.dll")
	procOpenClipboard              = winUser32.NewProc("OpenClipboard")
	procCloseClipboard             = winUser32.NewProc("CloseClipboard")
	procEmptyClipboard             = winUser32.NewProc("EmptyClipboard")
	procGetClipboardData           = winUser32.NewProc("GetClipboardData")
	procSetClipboardData           = winUser32.NewProc("SetClipboardData")
	procGetClipboardSequenceNumber = winUser32.NewProc("GetClipboardSequenceNumber")
	procGlobalAlloc                = winKernel32.NewProc("GlobalAlloc")
	procGlobalFree                 = winKernel32.NewProc("GlobalFree")
	procGlobalLock                 = winKernel32.NewProc("GlobalLock")
	procGlobalUnlock               = winKernel32.NewProc("GlobalUnlock")
	procGlobalSize                 = winKernel32.NewProc("GlobalSize")
	procRtlMoveMemory              = winKernel32.NewProc("RtlMoveMemory")

	winClipMu       sync.Mutex
	winClipSeqValid bool
	winClipLastSeq  uintptr
	winClipLastText string
)

func readOSClipboard() (string, string, error) {
	winClipMu.Lock()
	defer winClipMu.Unlock()

	seq, _, _ := procGetClipboardSequenceNumber.Call()
	if winClipSeqValid && seq != 0 && seq == winClipLastSeq {
		return winClipLastText, "", nil
	}

	r, _, err := procOpenClipboard.Call(0)
	if r == 0 {
		return "", "", err
	}
	defer procCloseClipboard.Call()

	hData, _, err := procGetClipboardData.Call(cfUnicodeText)
	if hData == 0 {
		winClipSeqValid = true
		winClipLastSeq = seq
		winClipLastText = ""
		return "", "", nil
	}

	sizeBytes, _, _ := procGlobalSize.Call(hData)
	if sizeBytes < 2 {
		return "", "", nil
	}
	maxUnits := int(sizeBytes / 2)
	if maxUnits > maxClipboardUTF16 {
		maxUnits = maxClipboardUTF16
	}

	ptr, _, err := procGlobalLock.Call(hData)
	if ptr == 0 {
		return "", "", err
	}
	defer procGlobalUnlock.Call(hData)

	raw := make([]uint16, maxUnits)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&raw[0])), ptr, uintptr(maxUnits*2))
	for i, u := range raw {
		if u == 0 {
			raw = raw[:i]
			break
		}
	}
	text := string(utf16.Decode(raw))
	winClipSeqValid = true
	winClipLastSeq = seq
	winClipLastText = text
	return text, "", nil
}

func writeOSClipboard(text string) error {
	winClipMu.Lock()
	defer winClipMu.Unlock()

	encoded := utf16.Encode([]rune(text))
	encoded = append(encoded, 0)
	byteLen := uintptr(len(encoded) * 2)

	hMem, _, err := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return err
	}
	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return err
	}
	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&encoded[0])), byteLen)
	procGlobalUnlock.Call(hMem)

	r, _, err := procOpenClipboard.Call(0)
	if r == 0 {
		procGlobalFree.Call(hMem)
		return err
	}
	defer procCloseClipboard.Call()

	procEmptyClipboard.Call()
	res, _, err := procSetClipboardData.Call(cfUnicodeText, hMem)
	if res == 0 {
		procGlobalFree.Call(hMem)
		if err != nil {
			return err
		}
		return errors.New("SetClipboardData failed")
	}
	// Ownership of hMem transfers to the OS after a successful SetClipboardData.
	seq, _, _ := procGetClipboardSequenceNumber.Call()
	winClipSeqValid = true
	winClipLastSeq = seq
	winClipLastText = text
	return nil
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
