package config

import (
	"errors"
	"os"
	"strings"
	"testing"
)

const disabledSeed = "[harness]\nname = \"agy\"\n\n" +
	"[harness.describe]\nname = \"agy\" # keep\nenabled = false\n\n" +
	"[harness.review]\nname = \"agy\"\n"

// A step is enabled unless its table says enabled = false; the flag is read
// from the file and shows up as the step's disabled flag in settings.
func TestDisabledStepIsReadFromConfigAndAbsentMeansEnabled(t *testing.T) {
	withModelsHome(t, disabledSeed)

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Harness.StepEnabled("describe") {
		t.Error("describe with enabled = false reports enabled")
	}
	for _, step := range []string{"review", "security", "diagrams", "layers"} {
		if !cfg.Harness.StepEnabled(step) {
			t.Errorf("%s reports disabled, want enabled (absent or layers)", step)
		}
	}

	settings, err := LoadModelSettings()
	if err != nil {
		t.Fatalf("LoadModelSettings: %v", err)
	}
	if !settings.Steps["describe"].Disabled {
		t.Errorf("describe settings = %+v, want disabled", settings.Steps["describe"])
	}
	if settings.Steps["review"].Disabled {
		t.Errorf("review settings = %+v, want enabled", settings.Steps["review"])
	}
}

// Saving rewrites only the enabled key: disabled steps get enabled = false,
// enabled steps lose the key, and the comments around it survive.
func TestSaveModelSettingsWritesAndClearsEnabledKey(t *testing.T) {
	path := withModelsHome(t, disabledSeed)
	settings, err := LoadModelSettings()
	if err != nil {
		t.Fatalf("LoadModelSettings: %v", err)
	}
	settings.Steps["describe"] = ModelStep{Provider: "agy"}
	settings.Steps["review"] = ModelStep{Provider: "agy", Disabled: true}
	if err := SaveModelSettings(settings); err != nil {
		t.Fatalf("SaveModelSettings: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := string(raw)
	if !strings.Contains(out, "[harness.describe]\nname = \"agy\" # keep\n") {
		t.Errorf("describe lost its key or comment:\n%s", out)
	}
	if strings.Contains(out, "[harness.describe]\nname = \"agy\" # keep\nenabled") {
		t.Errorf("enabled key should be removed from describe:\n%s", out)
	}
	if !strings.Contains(out, "[harness.review]\nenabled = false\nname = \"agy\"\n") {
		t.Errorf("review should carry enabled = false:\n%s", out)
	}

	reloaded, err := LoadModelSettings()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.Steps["describe"].Disabled || !reloaded.Steps["review"].Disabled {
		t.Errorf("round trip mismatch: describe=%+v review=%+v", reloaded.Steps["describe"], reloaded.Steps["review"])
	}
}

// Layering is the one step that always runs: both the settings write and a
// config file that disables it are refused.
func TestLayersCannotBeDisabled(t *testing.T) {
	path := withModelsHome(t, "[harness]\nname = \"agy\"\n")
	settings := ModelSettings{Steps: map[string]ModelStep{"layers": {Disabled: true}}}
	if err := SaveModelSettings(settings); !errors.Is(err, ErrInvalidModelSettings) {
		t.Fatalf("save err = %v, want ErrInvalidModelSettings", err)
	}
	if raw, _ := os.ReadFile(path); strings.Contains(string(raw), "layers") {
		t.Errorf("rejected save changed the file: %s", raw)
	}

	withModelsHome(t, "[harness.layers]\nenabled = false\n")
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "cannot be disabled") {
		t.Fatalf("Load err = %v, want a cannot-be-disabled error", err)
	}
}
