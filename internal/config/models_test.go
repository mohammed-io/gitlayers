package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withModelsHome points the global config at a temp file and returns it.
func withModelsHome(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".letsreview", "config.toml")
	orig := globalConfigPath
	globalConfigPath = func() string { return path }
	t.Cleanup(func() { globalConfigPath = orig })
	if content != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestSaveModelSettingsPreservesCommentsAndUnrelatedKeys(t *testing.T) {
	path := withModelsHome(t, "# my header\n[server]\naddr = \"127.0.0.1:60000\" # keep\n\n[harness]\nname = \"agy\"   # top\nmodel = \"m1\"\ntimeout = \"30m\"\n\n# commented example\n# name = \"codex\"\n[harness.review]\nname = \"codex\"\n")

	settings, err := LoadModelSettings()
	if err != nil {
		t.Fatalf("LoadModelSettings: %v", err)
	}
	settings.DefaultEffort = "high"
	settings.Steps["layers"] = ModelStep{Provider: "opencode", Model: "oc-1", Effort: "low"}
	delete(settings.Steps, "review")
	settings.Providers = map[string]ProviderModels{
		"codex": {Model: "gpt-x", Effort: "medium", Steps: map[string]ProviderStep{"describe": {Model: "gpt-d", Effort: "high"}}},
	}
	if err := SaveModelSettings(settings); err != nil {
		t.Fatalf("SaveModelSettings: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := string(raw)
	for _, want := range []string{
		"# my header",
		"addr = \"127.0.0.1:60000\" # keep",
		"name = \"agy\"   # top",
		"# name = \"codex\"",
		"reasoning = \"high\"",
		"[harness.layers]",
		"[harness.providers.codex]",
		"describe_reasoning = \"high\"",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("saved config missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "[harness.review]\nname") {
		t.Errorf("review step name should have been removed:\n%s", out)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("mode = %o, want 600 preserved", got)
	}

	reloaded, err := LoadModelSettings()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.DefaultEffort != "high" || reloaded.Steps["layers"].Effort != "low" ||
		reloaded.Providers["codex"].Steps["describe"].Effort != "high" {
		t.Errorf("round trip mismatch: %+v", reloaded)
	}
}

func TestSaveModelSettingsRejectsInvalidWithoutTouchingFile(t *testing.T) {
	const seed = "[harness]\nname = \"agy\"\n"
	path := withModelsHome(t, seed)

	err := SaveModelSettings(ModelSettings{DefaultProvider: "gemini"})
	if !errors.Is(err, ErrInvalidModelSettings) {
		t.Fatalf("err = %v, want ErrInvalidModelSettings", err)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != seed {
		t.Errorf("invalid save changed the file: %q", raw)
	}
}

func TestResolvePrecedence(t *testing.T) {
	settings := ModelSettings{
		DefaultProvider: "agy", DefaultModel: "gm", DefaultEffort: "low",
		Steps: map[string]ModelStep{
			"review":   {Provider: "codex", Model: "explicit"},
			"describe": {Provider: "codex"},
		},
		Providers: map[string]ProviderModels{
			"codex": {Model: "cdef", Effort: "cfx", Steps: map[string]ProviderStep{"describe": {Model: "cdesc"}}},
		},
	}
	cases := map[string][3]string{
		"review":   {"codex", "explicit", "cfx"},
		"describe": {"codex", "cdesc", "cfx"},
		"layers":   {"agy", "gm", "low"},
	}
	for step, want := range cases {
		provider, model, effort := settings.Resolve(step)
		if got := [3]string{provider, model, effort}; got != want {
			t.Errorf("Resolve(%s) = %v, want %v", step, got, want)
		}
	}
}

func TestResolveNeverLeaksGlobalIntoOtherProvider(t *testing.T) {
	settings := ModelSettings{
		DefaultProvider: "agy", DefaultModel: "gm", DefaultEffort: "low",
		Steps: map[string]ModelStep{"security": {Provider: "claude"}},
	}
	provider, model, effort := settings.Resolve("security")
	if provider != "claude" || model != "" || effort != "" {
		t.Errorf("Resolve(security) = %s/%s/%s, want claude with no inherited model or effort", provider, model, effort)
	}
}

func TestSaveModelSettingsValidation(t *testing.T) {
	cases := map[string]ModelSettings{
		"unknown default provider": {DefaultProvider: "gemini"},
		"empty provider map key":   {Providers: map[string]ProviderModels{"": {}}},
		"unknown step":             {Steps: map[string]ModelStep{"judge": {Model: "m"}}},
		"model too long":           {DefaultModel: strings.Repeat("m", maxValueLength+1)},
		"newline in model":         {DefaultModel: "a\nb"},
	}
	for name, s := range cases {
		t.Run(name, func(t *testing.T) {
			withModelsHome(t, "")
			if err := SaveModelSettings(s); !errors.Is(err, ErrInvalidModelSettings) {
				t.Errorf("err = %v, want ErrInvalidModelSettings", err)
			}
		})
	}
}
