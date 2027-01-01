//go:build !darwin

package main

import "github.com/getlantern/systray"

func startSystemTray(app *App) {
	go systray.Run(func() {
		systray.SetIcon(systemTrayIcon())
		systray.SetTitle("Bridge")
		systray.SetTooltip("Bridge · Everything, connected")

		showItem := systray.AddMenuItem("Open Bridge", "Show the Bridge window")
		systray.AddSeparator()
		sendClipItem := systray.AddMenuItem("Send Clipboard to Default Device", "Push clipboard to default paired peer")
		sendFilesItem := systray.AddMenuItem("Send Files…", "Choose files to send to default paired peer")
		toggleClipItem := systray.AddMenuItem("Toggle Clipboard Sync", "Pause or resume clipboard sync")
		systray.AddSeparator()
		quitItem := systray.AddMenuItem("Quit Bridge", "Stop Bridge")

		go func() {
			for {
				select {
				case <-showItem.ClickedCh:
					app.showWindow()
				case <-sendClipItem.ClickedCh:
					app.SendClipboardToDefaultPeer()
				case <-sendFilesItem.ClickedCh:
					app.PickAndSendFilesToDefaultPeer()
				case <-toggleClipItem.ClickedCh:
					app.ToggleClipboardPaused()
				case <-quitItem.ClickedCh:
					app.QuitApp()
					return
				}
			}
		}()
	}, func() {})
}

func stopSystemTray() {
	systray.Quit()
}
