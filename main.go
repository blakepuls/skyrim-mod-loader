package main

import (
	"embed"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if url := findNxmArg(os.Args[1:]); url != "" {
		logNXM("main received nxm arg exe=%q url=%s", os.Args[0], redactNXMArg(url))
		if forwardNXMToRunningInstance(url) {
			logNXM("forwarded nxm to running instance; exiting before Wails startup")
			return
		}
		logNXM("no running instance accepted nxm; starting Wails")
	}

	app := NewApp()

	err := wails.Run(&options.App{
		Title:            "Skyrim Mod Loader",
		Width:            1280,
		Height:           800,
		MinWidth:         960,
		MinHeight:        600,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 15, G: 15, B: 18, A: 1},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             []interface{}{app},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop: true,
		},
		// One running instance owns the window; clicking another nxm:// link
		// routes into it via OnSecondInstanceLaunch instead of opening a 2nd app.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "skyrim-mod-loader-nxm-58f3a1",
			OnSecondInstanceLaunch: app.onSecondInstance,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
