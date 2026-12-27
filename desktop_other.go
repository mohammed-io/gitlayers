//go:build !(darwin && cgo)

package main

import "context"

// desktopSupported is false where no native window is built: Linux, Windows,
// and macOS builds with CGO_ENABLED=0. Those builds keep the CLI and headless
// behaviour and never link a GUI toolkit.
var desktopSupported = false

func openDesktopWindow(context.Context, string, func()) error {
	return errDesktopUnsupported
}
