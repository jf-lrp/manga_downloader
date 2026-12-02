package main

import (
	"embed"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"github.com/jf-lrp/manga_downloader/internal/applog"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if logsDir := cacheDir("logs"); logsDir != "" {
		if closer, err := applog.Init(logsDir); err == nil {
			defer closer.Close()
		}
	}
	slog.Info("app starting")

	app := NewApp()

	err := wails.Run(&options.App{
		Title:     "Manga Downloader",
		Width:     1200,
		Height:    780,
		MinWidth:  900,
		MinHeight: 600,
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: app.files,
		},
		// Dropping a file on the window would otherwise open it inside the
		// app's webview. Dragging within the page still works.
		DragAndDrop:      &options.DragAndDrop{DisableWebViewDrop: true},
		BackgroundColour: &options.RGBA{R: 17, G: 18, B: 22, A: 1},
		Windows: &windows.Options{
			WebviewUserDataPath: webviewDataDir(),
			// The installer looks for this class to tell whether the app is
			// open; keep it in step with build/windows/installer/project.nsi.
			WindowClassName: "MangaDownloaderWindow",
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		slog.Error("wails run failed", "err", err)
		println("Error:", err.Error())
	}
}

// webviewDataDir is where the webview keeps the app's settings. Left empty,
// WebView2 names the folder after the exe file, so a renamed exe, such as
// each release's versioned download, would start with blank settings.
func webviewDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "manga_downloader", "webview")
}
