package main

import (
	"embed"
	"log"
	"os"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var icon []byte

func parseSendPathsFromArgs(args []string) []string {
	var paths []string
	afterSend := false
	for i, arg := range args {
		if i == 0 {
			continue
		}
		if strings.HasPrefix(arg, "-psn_") {
			continue
		}
		if arg == "--send" {
			afterSend = true
			continue
		}
		if afterSend {
			if arg != "" {
				paths = append(paths, arg)
			}
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if _, err := os.Stat(arg); err == nil {
			paths = append(paths, arg)
		}
	}
	return paths
}

func main() {
	app := NewApp()
	if initialPaths := parseSendPathsFromArgs(os.Args); len(initialPaths) > 0 {
		app.pendingSendPaths = initialPaths
	}
	startSystemTray(app)

	appMenu := menu.NewMenu()
	bridgeSub := appMenu.AddSubmenu("Bridge")
	bridgeSub.AddText("Show Window", keys.CmdOrCtrl("0"), func(_ *menu.CallbackData) {
		if app.ctx != nil {
			runtime.WindowUnminimise(app.ctx)
			runtime.Show(app.ctx)
		}
	})
	bridgeSub.AddSeparator()
	bridgeSub.AddText("Quit Bridge", keys.CmdOrCtrl("q"), func(_ *menu.CallbackData) {
		app.QuitApp()
	})
	appMenu.Append(menu.EditMenu())

	err := wails.Run(&options.App{
		Title:     "Bridge",
		Width:     1080,
		Height:    720,
		MinWidth:  860,
		MinHeight: 580,
		Menu:      appMenu,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 9, G: 9, B: 9, A: 1},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: false,
		},
		HideWindowOnClose: true,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "dev.bridge.app.singleinstance",
			OnSecondInstanceLaunch: func(data options.SecondInstanceData) {
				if paths := parseSendPathsFromArgs(data.Args); len(paths) > 0 {
					go app.SendPathsToDefaultPeer(paths)
					return
				}
				if app.ctx != nil {
					runtime.WindowUnminimise(app.ctx)
					runtime.Show(app.ctx)
				}
			},
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Bind: []interface{}{
			app,
		},
		Mac: &mac.Options{
			TitleBar:   mac.TitleBarHiddenInset(),
			Appearance: mac.NSAppearanceNameDarkAqua,
			About: &mac.AboutInfo{
				Title:   "Bridge",
				Message: "Local-first, privacy-focused device connectivity.\nTLS 1.3 · ECDSA P-256 · Zero Cloud",
			},
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.Dark,
			CustomTheme: &windows.ThemeSettings{
				DarkModeTitleBar:          windows.RGB(9, 9, 9),
				DarkModeTitleBarInactive:  windows.RGB(9, 9, 9),
				DarkModeTitleText:         windows.RGB(245, 245, 245),
				DarkModeTitleTextInactive: windows.RGB(153, 153, 153),
				DarkModeBorder:            windows.RGB(41, 41, 41),
				DarkModeBorderInactive:    windows.RGB(41, 41, 41),
			},
		},
		Linux: &linux.Options{
			Icon:                icon,
			ProgramName:         "Bridge",
			WindowIsTranslucent: false,
		},
	})
	stopSystemTray()
	if err != nil {
		log.Fatal(err)
	}
}
