package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDesktopCommandIsWiredWithServeFlags(t *testing.T) {
	root := newRootCmd(context.Background())
	desk, _, err := root.Find([]string{"app"})
	if err != nil || desk.Name() != "app" {
		t.Fatalf("app subcommand not registered: %v", err)
	}
	if old, _, err := root.Find([]string{"desktop"}); err != nil || old != desk {
		t.Fatalf("the v0.1.0 name must still open the app: %v", err)
	}
	for _, flag := range []string{"addr", "db", "open", "allow-remote", "generate-layers"} {
		if desk.Flags().Lookup(flag) == nil {
			t.Fatalf("app must accept --%s like the browser command", flag)
		}
	}
}

// runInProcess keeps the app command in this test process: no bundle
// relaunch, whatever platform the test runs on.
func runInProcess(t *testing.T) {
	t.Helper()
	origLauncher := desktopBundleLauncher
	desktopBundleLauncher = func([]string) (bool, error) { return false, nil }
	t.Cleanup(func() { desktopBundleLauncher = origLauncher })
}

func TestDesktopRefusesUnsupportedBuildBeforeServing(t *testing.T) {
	origSupported := desktopSupported
	desktopSupported = false
	defer func() { desktopSupported = origSupported }()
	runInProcess(t)
	t.Setenv("HOME", t.TempDir())

	addr := reserveAddr(t)
	root := newRootCmd(context.Background())
	root.SetArgs([]string{"app", "--addr", addr, filepath.Join(t.TempDir(), "missing-repo")})
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SilenceUsage = true
	err := root.Execute()
	if !errors.Is(err, errDesktopUnsupported) {
		t.Fatalf("expected the unsupported-build error before any repo work, got: %v", err)
	}
	if conn, dialErr := net.DialTimeout("tcp", addr, time.Second); dialErr == nil {
		conn.Close()
		t.Fatal("no server may start when the desktop window is unavailable")
	}
}

func TestDesktopWindowShowsServedProjectAndStopsServerOnClose(t *testing.T) {
	origSupported, origWindow, origPidFile := desktopSupported, runDesktopWindow, pidFilePath
	desktopSupported = true
	defer func() {
		desktopSupported, runDesktopWindow, pidFilePath = origSupported, origWindow, origPidFile
	}()
	runInProcess(t)
	t.Setenv("HOME", t.TempDir())
	pidPath := filepath.Join(t.TempDir(), "server.pid")
	pidFilePath = func() string { return pidPath }

	addr := reserveAddr(t)
	repo := makeDirtyRepo(t)
	db := filepath.Join(t.TempDir(), "review.db")

	var windowURL string
	var pageStatus int
	var steps []string
	runDesktopWindow = func(ctx context.Context, url string, stopServer func(func([]string))) error {
		windowURL = url
		resp, err := http.Get(url)
		if err != nil {
			return err
		}
		resp.Body.Close()
		pageStatus = resp.StatusCode
		// Quitting the app runs the shutdown hook before the process exits.
		stopServer(func(sofar []string) { steps = sofar })
		return nil
	}

	root := newRootCmd(context.Background())
	root.SetArgs([]string{"app", "--addr", addr, "--db", db, "--generate-layers=false", repo})
	var out bytes.Buffer
	root.SetOut(&out)
	if err := root.Execute(); err != nil {
		t.Fatalf("app run: %v\n%s", err, out.String())
	}

	if !strings.HasPrefix(windowURL, "http://"+addr+"/project/") || !strings.HasSuffix(windowURL, "/overview") {
		t.Fatalf("window must open the server's project UI, got %q", windowURL)
	}
	if pageStatus != http.StatusOK {
		t.Fatalf("window page must load from the server, got status %d", pageStatus)
	}
	want := []string{"Stopping review runs", "Closing open connections", "Waiting for AI tools to stop", "Saving review data"}
	if !slices.Equal(steps, want) {
		t.Fatalf("shutdown steps = %q, want %q", steps, want)
	}
	if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
		t.Fatal("closing the window must shut the owned server down and drop its pid entry")
	}
	if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		conn.Close()
		t.Fatal("server still listening after the window closed")
	}
}
