package main

import (
	"context"
	"errors"
	"os"
	"sync"

	"github.com/spf13/cobra"
)

// errDesktopUnsupported explains why `gitlayers app` cannot open a
// window in this build. Only macOS builds with cgo carry the window.
var errDesktopUnsupported = errors.New("gitlayers app needs a macOS build with cgo (go install on macOS); on this platform run `gitlayers <repo>` and open the printed URL")

// runDesktopWindow shows url in a native window on the calling goroutine
// and blocks until the window closes or ctx ends. stopServer must be called
// before the process exits on quit: it cancels the server and waits for its
// graceful shutdown, calling progress for each step. Each platform file provides it alongside
// desktopSupported.
var runDesktopWindow = openDesktopWindow

// desktopBundleLauncher hands the command to a named .app bundle so macOS
// shows the GitLayers name. It reports handled=true when the bundle ran the
// command instead. Only macOS sets it; elsewhere the command runs in place.
var desktopBundleLauncher = func(args []string) (bool, error) { return false, nil }

// newDesktopCmd serves a repo exactly like `gitlayers <repo>` and shows the
// review UI in a native window instead of a browser tab. The server keeps
// the same loopback bind, Host/Origin guard, and SSE stream.
func newDesktopCmd(ctx context.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "app [<repo>]",
		Aliases: []string{"desktop"}, // the name in v0.1.0
		Short:   "Open the review UI in a native desktop window",
		Long: "Serves the repo like `gitlayers <repo>` (joining a running server when one\n" +
			"owns the address) and shows the same web UI in a native window. Closing the\n" +
			"window stops this process's server; joining processes only drop their heartbeat.\n\n" +
			"Native windows are available in macOS builds with cgo. Other platforms print\n" +
			"an error without starting a server.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !desktopSupported {
				cmd.SilenceUsage = true // the flags are fine; the build is not
				return errDesktopUnsupported
			}
			if handled, err := desktopBundleLauncher(os.Args[1:]); handled {
				return err
			}
			repo := "."
			if len(args) == 1 {
				repo = args[0]
			}
			return runDesktop(ctx, cmd, repo)
		},
	}
	addServeFlags(cmd)
	return cmd
}

// runDesktop starts serving in the background and runs the window on the
// calling goroutine: macOS requires the UI on the main thread. Closing the
// window cancels the server; a server that fails before it is ready is
// reported without opening a window.
func runDesktop(ctx context.Context, cmd *cobra.Command, repo string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	ready := make(chan string, 1)
	served := make(chan error, 1)
	steps := &shutdownSteps{}
	go func() {
		served <- serveRepo(ctx, cmd, repo, serveHooks{
			onReady:        func(url string) { ready <- url },
			onShutdownStep: steps.add,
		})
	}()

	// Cocoa exits the process as soon as the app terminates, so the shutdown
	// must finish inside the quit path. waitServed is safe to call from the
	// quit hook and again after the window returns.
	var once sync.Once
	var serveErr error
	waitServed := func() error {
		once.Do(func() {
			cancel()
			serveErr = <-served
		})
		return serveErr
	}

	select {
	case url := <-ready:
		windowErr := runDesktopWindow(ctx, url, func(progress func(done []string)) {
			steps.watch(progress)
			_ = waitServed()
		})
		return errors.Join(windowErr, waitServed())
	case err := <-served:
		return err
	}
}
