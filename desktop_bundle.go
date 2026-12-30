package main

import (
	"context"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/mohammed-io/gitlayers/internal/proc"
)

// appBundleName is the macOS bundle the desktop window runs from. macOS takes
// the menu-bar title, About and Dock name from the bundle's Info.plist, so a
// bare `go install` binary (named "gitlayers") cannot show "GitLayers".
const (
	appDisplayName  = "GitLayers"
	appBundleName   = appDisplayName + ".app"
	appBundleID     = "io.github.mohammed-io.gitlayers"
	appBundleEnv    = "GITLAYERS_APP_BUNDLE"
	appBundleMinOS  = "11.0"
	appBundleExeDir = "Contents/MacOS"
)

// appBundleDir is the cache location for the generated bundle:
// <UserCacheDir>/gitlayers/GitLayers.app.
func appBundleDir(cacheDir string) string {
	return filepath.Join(cacheDir, "gitlayers", appBundleName)
}

// infoPlist renders the bundle's Info.plist. version is the release version;
// anything that is not a dotted number (dev builds) becomes 0.0.0.
func infoPlist(version string) string {
	short := strings.TrimPrefix(version, "v")
	if short == "" || short[0] < '0' || short[0] > '9' {
		short = "0.0.0"
	}
	values := []struct{ key, value string }{
		{"CFBundleName", appDisplayName},
		{"CFBundleDisplayName", appDisplayName},
		{"CFBundleIdentifier", appBundleID},
		{"CFBundleExecutable", appDisplayName},
		{"CFBundleIconFile", appIconName},
		{"CFBundlePackageType", "APPL"},
		{"CFBundleShortVersionString", short},
		{"CFBundleVersion", short},
		{"LSMinimumSystemVersion", appBundleMinOS},
		{"NSHighResolutionCapable", ""},
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0"><dict>` + "\n")
	for _, v := range values {
		fmt.Fprintf(&b, "\t<key>%s</key>\n", html.EscapeString(v.key))
		switch v.key {
		case "NSHighResolutionCapable":
			b.WriteString("\t<true/>\n")
		default:
			fmt.Fprintf(&b, "\t<string>%s</string>\n", html.EscapeString(v.value))
		}
	}
	b.WriteString("</dict></plist>\n")
	return b.String()
}

// writeAppBundle creates or refreshes the bundle at bundleDir with a copy of
// the running executable and its Info.plist, and returns the path of the
// executable inside the bundle. Files are replaced by rename, so a window
// that is still running from an earlier copy keeps its inode.
func writeAppBundle(bundleDir string, exePath string, version string) (string, error) {
	macOS := filepath.Join(bundleDir, appBundleExeDir)
	if err := os.MkdirAll(macOS, 0o755); err != nil {
		return "", fmt.Errorf("create app bundle: %w", err)
	}
	bundleExe := filepath.Join(macOS, appDisplayName)
	if err := copyExecutable(exePath, bundleExe); err != nil {
		return "", fmt.Errorf("copy executable into app bundle: %w", err)
	}
	resources := filepath.Join(bundleDir, "Contents", "Resources")
	if err := os.MkdirAll(resources, 0o755); err != nil {
		return "", fmt.Errorf("create app bundle: %w", err)
	}
	if err := replaceFile(filepath.Join(resources, appIconName+".icns"), appIcon, 0o644); err != nil {
		return "", fmt.Errorf("write app icon: %w", err)
	}
	plist := filepath.Join(bundleDir, "Contents", "Info.plist")
	if err := replaceFile(plist, []byte(infoPlist(version)), 0o644); err != nil {
		return "", fmt.Errorf("write Info.plist: %w", err)
	}
	// Ad-hoc signing seals the bundle so macOS treats it as one app. It is
	// best effort: the bundle still launches without it.
	_, _ = proc.Run(context.Background(), "codesign", []string{"--force", "--sign", "-", bundleDir}, proc.Options{})
	return bundleExe, nil
}

func copyExecutable(src string, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	return replaceFile(dst, data, 0o755)
}

func replaceFile(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// relaunchInBundle runs the app command from the generated bundle so the
// window carries the GitLayers name. It returns handled=false when this
// process already runs from the bundle (the child sets appBundleEnv).
func relaunchInBundle(args []string, exePath string, cacheDir string, version string) (bool, error) {
	if os.Getenv(appBundleEnv) == "1" {
		return false, nil
	}
	bundleExe, err := writeAppBundle(appBundleDir(cacheDir), exePath, version)
	if err != nil {
		return true, err
	}
	// Kept on os/exec: Laravel's process runner always pipes stdin and runs
	// the child in its own process group, while this re-exec must inherit
	// the terminal's os.Stdin/out/err and stay in the caller's process group.
	child := exec.Command(bundleExe, args...)
	child.Env = append(os.Environ(), appBundleEnv+"=1")
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := child.Run(); err != nil {
		return true, fmt.Errorf("gitlayers app (%s): %w", bundleExe, err)
	}
	return true, nil
}
