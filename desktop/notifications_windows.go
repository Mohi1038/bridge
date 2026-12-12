//go:build windows

package main

import (
	"log"

	"gopkg.in/toast.v1"
)

func dispatchWindowsToast(title, body string) {
	notification := toast.Notification{
		AppID:   "Bridge",
		Title:   safeToastText(title),
		Message: safeToastText(body),
	}
	if err := notification.Push(); err != nil {
		log.Printf("Bridge Windows notification failed: %v", err)
	}
}
