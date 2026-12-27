//go:build darwin && cgo

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// newMenuTestApp creates the Wails app the menu roles read their labels from.
func newMenuTestApp(t *testing.T) {
	t.Helper()
	application.New(application.Options{Name: appDisplayName})
}

func TestDesktopAppMenuHasTheStandardMacMenus(t *testing.T) {
	newMenuTestApp(t)
	menu := buildAppMenu(appDisplayName, func() {}, func() {})

	for _, label := range []string{appDisplayName, "File", "Edit", "View", "Window", "Help"} {
		if menu.FindByLabel(label) == nil {
			t.Fatalf("menu bar is missing the %q menu", label)
		}
	}
}

func TestDesktopAppMenuRolesCoverAppFileEditViewWindow(t *testing.T) {
	newMenuTestApp(t)
	menu := buildAppMenu(appDisplayName, func() {}, func() {})

	roles := map[string]application.Role{
		"About":        application.About,
		"Services":     application.ServicesMenu,
		"Hide":         application.Hide,
		"Hide Others":  application.HideOthers,
		"Show All":     application.UnHide,
		"Quit":         application.Quit,
		"Close Window": application.CloseWindow,
		"Undo":         application.Undo,
		"Redo":         application.Redo,
		"Cut":          application.Cut,
		"Copy":         application.Copy,
		"Paste":        application.Paste,
		"Select All":   application.SelectAll,
		"Reload":       application.Reload,
		"Zoom In":      application.ZoomIn,
		"Zoom Out":     application.ZoomOut,
		"Actual Size":  application.ResetZoom,
		"Full Screen":  application.ToggleFullscreen,
		"Minimize":     application.Minimise,
		"Zoom":         application.Zoom,
	}
	for name, role := range roles {
		if menu.FindByRole(role) == nil {
			t.Errorf("menu is missing %s (role %d)", name, role)
		}
	}
}

func TestDesktopSettingsItemIsCmdCommaInTheAppMenu(t *testing.T) {
	newMenuTestApp(t)
	menu := buildAppMenu(appDisplayName, func() {}, func() {})

	item := menu.FindByLabel(settingsMenuLabel)
	if item == nil {
		t.Fatalf("app menu is missing %q", settingsMenuLabel)
	}
	if got := item.GetAccelerator(); got != settingsAccelerator {
		t.Fatalf("Settings accelerator = %q, want %q", got, settingsAccelerator)
	}
	if settingsAccelerator != "Cmd+," {
		t.Fatalf("Cmd+, must be the Settings accelerator, got %q", settingsAccelerator)
	}
}

func TestDesktopSettingsScriptDispatchesTheWebEvent(t *testing.T) {
	// The Go side and the SPA must agree on the event name; read the web
	// constant so a rename on either side fails here.
	web, err := os.ReadFile(filepath.Join("internal", "server", "web", "src", "lib", "settings-route.ts"))
	if err != nil {
		t.Fatal(err)
	}
	const eventName = "letsreview:open-settings"
	if !strings.Contains(string(web), `OPEN_SETTINGS_EVENT = "`+eventName+`"`) {
		t.Fatalf("web constant must be %q", eventName)
	}
	if !strings.Contains(settingsScript, eventName) {
		t.Fatalf("settings script must dispatch %q, got %s", eventName, settingsScript)
	}
}

func TestDesktopWindowTitleAndAppNameAreLetsReview(t *testing.T) {
	if appDisplayName != "LetsReview" {
		t.Fatalf("display name = %q", appDisplayName)
	}
	if got := strings.TrimSuffix(appBundleName, ".app"); got != appDisplayName {
		t.Fatalf("bundle name %q must match the display name", appBundleName)
	}
}
