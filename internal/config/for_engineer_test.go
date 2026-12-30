package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForEngineerIsSavedAndReadPerStep(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	on, off := true, false
	settings := ModelSettings{Steps: map[string]ModelStep{
		"security": {ForEngineer: &on},
		"layers":   {ForEngineer: &off},
	}}
	if err := SaveModelSettings(settings); err != nil {
		t.Fatal(err)
	}
	got, err := LoadModelSettings()
	if err != nil {
		t.Fatal(err)
	}
	for step, want := range map[string]bool{"security": true, "layers": false} {
		if value := got.Steps[step].ForEngineer; value == nil || *value != want {
			t.Errorf("%s for_engineer = %v, want %v", step, value, want)
		}
	}

	// Back to the default: the key leaves the file.
	if err := SaveModelSettings(ModelSettings{}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(home, ".letsreview", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "for_engineer") {
		t.Errorf("an unset switch must leave no key:\n%s", raw)
	}
}
