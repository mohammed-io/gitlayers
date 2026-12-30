package browser

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func TestOpenerForEachPlatform(t *testing.T) {
	cases := []struct {
		goos string
		url  string
		want []string
	}{
		{"darwin", "http://127.0.0.1:55492/x", []string{"open", "http://127.0.0.1:55492/x"}},
		{"windows", "http://127.0.0.1:55492/x", []string{"cmd", "/c", "start", "http://127.0.0.1:55492/x"}},
		{"linux", "http://127.0.0.1:55492/x", []string{"xdg-open", "http://127.0.0.1:55492/x"}},
	}
	for _, tc := range cases {
		t.Run(tc.goos, func(t *testing.T) {
			program, args := opener(tc.goos, tc.url)
			got := append([]string{program}, args...)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("opener = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestOpenLaunchesThePlatformOpener(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fake opener is POSIX-only")
	}
	program, _ := opener(runtime.GOOS, "x")
	dir := t.TempDir()
	log := filepath.Join(t.TempDir(), "url")
	script := "#!/bin/sh\nprintf '%s' \"$1\" > " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, program), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	const url = "http://127.0.0.1:55492/project/abc/overview"
	Open(url)
	deadline := time.Now().Add(15 * time.Second)
	for {
		got, err := os.ReadFile(log)
		if err == nil {
			if string(got) != url {
				t.Fatalf("opened url = %q, want %q", got, url)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("opener did not run: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestOpenIgnoresAMissingOpener(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PATH behavior differs on Windows")
	}
	t.Setenv("PATH", t.TempDir())
	Open("http://127.0.0.1:55492/x")
}

func TestOpenDoesNotWaitForTheOpener(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fake opener is POSIX-only")
	}
	program, _ := opener(runtime.GOOS, "x")
	dir := t.TempDir()
	script := "#!/bin/sh\n/bin/sleep 2\n"
	if err := os.WriteFile(filepath.Join(dir, program), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	start := time.Now()
	Open("http://127.0.0.1:55492/x")
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Open blocked for %s", elapsed)
	}
}

func TestOpenerUsesTheURLArgumentVerbatim(t *testing.T) {
	url := "http://127.0.0.1:55492/project/a b/overview?x=1&y=2"
	_, args := opener("darwin", url)
	if len(args) != 1 || args[0] != url {
		t.Fatalf("args = %#v", args)
	}
}
