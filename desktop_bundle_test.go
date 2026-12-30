package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInfoPlistNamesTheAppLetsReview(t *testing.T) {
	plist := infoPlist("v0.2.1")
	for _, want := range []string{
		"<key>CFBundleName</key>\n\t<string>LetsReview</string>",
		"<key>CFBundleDisplayName</key>\n\t<string>LetsReview</string>",
		"<key>CFBundleExecutable</key>\n\t<string>LetsReview</string>",
		"<key>CFBundlePackageType</key>\n\t<string>APPL</string>",
		"<key>CFBundleShortVersionString</key>\n\t<string>0.2.1</string>",
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("Info.plist missing %q:\n%s", want, plist)
		}
	}
}

func TestInfoPlistUsesZeroVersionForDevBuilds(t *testing.T) {
	if plist := infoPlist("dev"); !strings.Contains(plist, "<string>0.0.0</string>") {
		t.Fatalf("dev build must get a numeric short version, got:\n%s", plist)
	}
}

func TestWriteAppBundleCopiesExecutableIntoNamedBundle(t *testing.T) {
	src := filepath.Join(t.TempDir(), "letsreview")
	payload := []byte("fake-binary-bytes")
	if err := os.WriteFile(src, payload, 0o755); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(t.TempDir(), "LetsReview.app")

	exe, err := writeAppBundle(bundle, src, "v1.0.0")
	if err != nil {
		t.Fatalf("writeAppBundle: %v", err)
	}
	if want := filepath.Join(bundle, "Contents", "MacOS", "LetsReview"); exe != want {
		t.Fatalf("bundle executable = %q, want %q", exe, want)
	}
	got, err := os.ReadFile(exe)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("bundle executable contents = %q, %v", got, err)
	}
	info, err := os.Stat(exe)
	if err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("bundle executable must be runnable, mode=%v err=%v", info.Mode(), err)
	}
	plist, err := os.ReadFile(filepath.Join(bundle, "Contents", "Info.plist"))
	if err != nil || !strings.Contains(string(plist), "<string>LetsReview</string>") {
		t.Fatalf("Info.plist not written: %v", err)
	}
}

func TestWriteAppBundleReplacesAnExistingCopy(t *testing.T) {
	src := filepath.Join(t.TempDir(), "letsreview")
	bundle := filepath.Join(t.TempDir(), "LetsReview.app")
	if err := os.WriteFile(src, []byte("first"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := writeAppBundle(bundle, src, "v1.0.0"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("second"), 0o755); err != nil {
		t.Fatal(err)
	}
	exe, err := writeAppBundle(bundle, src, "v1.0.1")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(exe)
	if string(got) != "second" {
		t.Fatalf("second write must refresh the bundle executable, got %q", got)
	}
}

func TestRelaunchInBundleStaysPutInsideTheBundle(t *testing.T) {
	t.Setenv(appBundleEnv, "1")
	cache := t.TempDir()
	handled, err := relaunchInBundle([]string{"app", "."}, filepath.Join(cache, "missing"), cache, "v1.0.0")
	if handled || err != nil {
		t.Fatalf("inside the bundle the command must run in place: handled=%v err=%v", handled, err)
	}
	if _, statErr := os.Stat(appBundleDir(cache)); !os.IsNotExist(statErr) {
		t.Fatal("no bundle may be written when already running from one")
	}
}

func TestAppBundleLivesInUserCacheDir(t *testing.T) {
	cache := "/Users/example/Library/Caches"
	if got, want := appBundleDir(cache), filepath.Join(cache, "letsreview", "LetsReview.app"); got != want {
		t.Fatalf("bundle dir = %q, want %q", got, want)
	}
}

func TestWriteAppBundleAdHocSignsBestEffort(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fake codesign is POSIX-only")
	}
	dir := t.TempDir()
	log := filepath.Join(t.TempDir(), "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, "codesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	src := filepath.Join(t.TempDir(), "letsreview")
	if err := os.WriteFile(src, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(t.TempDir(), "LetsReview.app")
	if _, err := writeAppBundle(bundle, src, "v1.0.0"); err != nil {
		t.Fatalf("writeAppBundle: %v", err)
	}
	got, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("codesign did not run: %v", err)
	}
	want := "--force\n--sign\n-\n" + bundle
	if strings.TrimSpace(string(got)) != want {
		t.Fatalf("codesign args = %q, want %q", strings.TrimSpace(string(got)), want)
	}
}

func TestWriteAppBundleIgnoresCodesignFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fake codesign is POSIX-only")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "codesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	src := filepath.Join(t.TempDir(), "letsreview")
	if err := os.WriteFile(src, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(t.TempDir(), "LetsReview.app")
	if _, err := writeAppBundle(bundle, src, "v1.0.0"); err != nil {
		t.Fatalf("codesign failure must not fail the bundle: %v", err)
	}
}
