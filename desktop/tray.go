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
		quitItem := systray.AddMenuItem("Quit Bridge", "Stop Bridge")

		go func() {
			for {
				select {
				case <-showItem.ClickedCh:
					app.showWindow()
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
