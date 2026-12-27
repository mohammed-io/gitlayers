//go:build darwin && cgo

package main

import (
	"context"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// desktopSupported is true where the Wails macOS window can be linked.
var desktopSupported = true

// Cocoa requires the UI on the process's main thread. Pinning the main
// goroutine during package init keeps it there for the whole of main.main,
// where `letsreview desktop` runs the window.
func init() {
	runtime.LockOSThread()
}

// openDesktopWindow shows url in a Wails WebView window and blocks until the
// window closes or ctx ends. The page is the server's own UI, so the Host and
// Origin guard and SSE behave as they do in a browser tab.
func openDesktopWindow(ctx context.Context, url string) error {
	app := application.New(application.Options{
		Name:        "letsreview",
		Description: "Local web UI for reviewing AI-generated code changes",
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "letsreview",
		Width:  1280,
		Height: 860,
		URL:    url,
	})

	stop := context.AfterFunc(ctx, app.Quit)
	defer stop()
	return app.Run()
}
