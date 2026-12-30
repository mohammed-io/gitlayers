// Package browser opens a URL in the user's default browser without waiting
// for the opening command to exit.
package browser

import (
	"context"
	"runtime"

	"go.laravel.com/process"
)

// runner is standalone with no timeout: the opener is fire-and-forget and must
// not be killed or wait on callers.
var runner = process.New(process.Options{}).Timeout(0)

// Open launches the platform's URL opener and returns immediately. Errors are
// intentionally ignored: the URL is also printed to the terminal.
func Open(url string) {
	program, args := opener(runtime.GOOS, url)
	_, _ = runner.Start(context.Background(), program, args...)
}

func opener(goos, url string) (string, []string) {
	switch goos {
	case "darwin":
		return "open", []string{url}
	case "windows":
		return "cmd", []string{"/c", "start", url}
	default:
		return "xdg-open", []string{url}
	}
}
