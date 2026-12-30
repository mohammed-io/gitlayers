//go:build darwin && cgo

package main

import (
	"context"
	"os"
	"runtime"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/mohammed-io/gitlayers/internal/version"
)

// desktopSupported is true where the Wails macOS window can be linked.
var desktopSupported = true

// settingsMenuLabel and settingsAccelerator define the app menu's Settings…
// item (Cmd+,).
const (
	settingsMenuLabel   = "Settings…"
	settingsAccelerator = "Cmd+,"
	helpURL             = "https://github.com/mohammed-io/gitlayers"
)

// settingsScript asks the SPA to open its settings overlay on the current
// page. The event name is the web constant OPEN_SETTINGS_EVENT in
// internal/server/web/src/lib/settings-route.ts; the test in
// desktop_darwin_test.go keeps the two in step.
const settingsScript = `window.dispatchEvent(new Event("gitlayers:open-settings"));`

func init() {
	// Cocoa requires the UI on the process's main thread. Pinning the main
	// goroutine during package init keeps it there for the whole of main.main,
	// where `gitlayers app` runs the window.
	runtime.LockOSThread()
	desktopBundleLauncher = func(args []string) (bool, error) {
		exe, err := os.Executable()
		if err != nil {
			return true, err
		}
		cache, err := os.UserCacheDir()
		if err != nil {
			return true, err
		}
		return relaunchInBundle(args, exe, cache, version.Version)
	}
}

// buildAppMenu is the full standard macOS menu bar. Roles give the native
// behaviour (Edit items act on the WebView through the responder chain);
// the app menu's Settings… item is the only custom action.
func buildAppMenu(name string, showSettings func(), openHelp func()) *application.Menu {
	root := application.NewMenu()

	appMenu := root.AddSubmenu(name)
	appMenu.AddRole(application.About)
	appMenu.AddSeparator()
	appMenu.Add(settingsMenuLabel).
		SetAccelerator(settingsAccelerator).
		OnClick(func(*application.Context) { showSettings() })
	appMenu.AddSeparator()
	appMenu.AddRole(application.ServicesMenu)
	appMenu.AddSeparator()
	appMenu.AddRole(application.Hide)
	appMenu.AddRole(application.HideOthers)
	appMenu.AddRole(application.UnHide)
	appMenu.AddSeparator()
	appMenu.AddRole(application.Quit)

	root.AddRole(application.FileMenu)
	root.AddRole(application.EditMenu)
	root.AddRole(application.ViewMenu)
	root.AddRole(application.WindowMenu)

	// A menu titled "Help" gets macOS's Help search automatically.
	helpMenu := root.AddSubmenu("Help")
	helpMenu.Add(name + " on GitHub").OnClick(func(*application.Context) { openHelp() })
	return root
}

// openDesktopWindow shows url in a Wails WebView window and blocks until the
// window closes or ctx ends. The page is the server's own UI, so the Host and
// Origin guard and SSE behave as they do in a browser tab.
func openDesktopWindow(ctx context.Context, url string, stopServer func(progress func([]string))) error {
	var app *application.App
	var window *application.WebviewWindow
	var stopping, stopped atomic.Bool
	stop := func() {
		stopServer(func(steps []string) { window.ExecJS(shutdownScreenScript(steps)) })
		stopped.Store(true)
	}
	// Quitting is refused until the server has stopped, so the main thread
	// stays free to draw the shutdown screen. The stop goroutine quits again.
	shouldQuit := func() bool {
		if stopped.Load() {
			return true
		}
		if !stopping.Swap(true) {
			go func() {
				stop()
				app.Quit()
			}()
		}
		return false
	}
	app = application.New(application.Options{
		Name:        appDisplayName,
		Description: "Local web UI for reviewing AI-generated code changes",
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		ShouldQuit: shouldQuit,
		// The server finishes its shutdown (store close, pid entry removed)
		// before Cocoa exits the process, even if a quit skips ShouldQuit.
		OnShutdown: func() {
			// The main thread is blocked here, so drawing would deadlock.
			if !stopping.Load() {
				stopServer(func([]string) {})
			}
		},
	})
	app.Menu.Set(buildAppMenu(appDisplayName, func() {
		if win := app.Window.Current(); win != nil {
			win.ExecJS(settingsScript)
		}
	}, func() {
		_ = app.Browser.OpenURL(helpURL)
	}))
	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  appDisplayName,
		Width:  1280,
		Height: 860,
		URL:    url,
	})
	// The close button quits the app, so keep the window open to show the
	// shutdown screen.
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if !stopped.Load() {
			event.Cancel()
			go app.Quit()
		}
	})

	cancelQuit := context.AfterFunc(ctx, app.Quit)
	defer cancelQuit()
	return app.Run()
}
