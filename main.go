package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// No log file unless the user asked for one in settings. The logging
	// package discards by default (windowsgui has no stderr to fall back on);
	// NewApp turns it on if the stored preference says so.
	app := NewApp()

	err := wails.Run(&options.App{
		Title:     "Chrome-Mask — 指纹浏览器",
		Width:     1280,
		Height:    840,
		MinWidth:  1080,
		MinHeight: 680,
		// Fixed-size by default (settings → 界面 → 锁定程序大小). Read here so the
		// window is created with the right frame; the toggle applies in place.
		DisableResize:     app.lockWindowSize(),
		Fullscreen:        false,
		Frameless:         false,
		StartHidden:       false,
		HideWindowOnClose: false,
		BackgroundColour:  &options.RGBA{R: 11, G: 18, B: 33, A: 255},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			Theme: windows.Dark,
		},
	})
	if err != nil {
		log.Fatalf("wails: %v", err)
	}
}
