package main

import (
	"testing"

	"github.com/mohammed-io/letsreview/internal/config"
)

// Saved global model settings reach the pipeline options, provider-aware,
// and a later save applies to the next resolution with no restart.
func TestPipelineOptionsFollowSavedModelSettings(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := t.TempDir()

	saved := config.ModelSettings{
		DefaultProvider: "codex",
		DefaultModel:    "gpt-a",
		DefaultEffort:   "high",
		Steps:           map[string]config.ModelStep{"review": {Provider: "claude"}},
		Providers: map[string]config.ProviderModels{
			"claude": {Model: "claude-b", Effort: "low"},
		},
	}
	if err := config.SaveModelSettings(saved); err != nil {
		t.Fatalf("SaveModelSettings: %v", err)
	}

	resolve := func() (opts struct {
		layersBin, layersModel, layersEffort, reviewBin, reviewModel, reviewEffort string
	}) {
		cfg, err := config.Load(repo)
		if err != nil {
			t.Fatalf("config.Load: %v", err)
		}
		gen, err := pipelineOptions(layersCommand(t), &cfg)
		if err != nil {
			t.Fatalf("pipelineOptions: %v", err)
		}
		opts.layersBin, opts.layersModel, opts.layersEffort = gen.LayersBin, gen.LayersModel, gen.LayersReasoning
		opts.reviewBin, opts.reviewModel, opts.reviewEffort = gen.ReviewBin, gen.ReviewModel, gen.ReviewReasoning
		return opts
	}

	first := resolve()
	if first.layersBin != "codex" || first.layersModel != "gpt-a" || first.layersEffort != "high" {
		t.Errorf("layers = %+v, want codex/gpt-a/high from global defaults", first)
	}
	if first.reviewBin != "claude" || first.reviewModel != "claude-b" || first.reviewEffort != "low" {
		t.Errorf("review = %+v, want claude/claude-b/low from provider settings", first)
	}

	// A flag that picks a different bin must not inherit the config
	// provider's model or effort.
	cmd := layersCommand(t)
	if err := cmd.Flags().Set("layers-bin", "opencode"); err != nil {
		t.Fatalf("set flag: %v", err)
	}
	cfg, err := config.Load(repo)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	overridden, err := pipelineOptions(cmd, &cfg)
	if err != nil {
		t.Fatalf("pipelineOptions: %v", err)
	}
	if overridden.LayersBin != "opencode" || overridden.LayersModel != "" || overridden.LayersReasoning != "" {
		t.Errorf("layers with --layers-bin opencode = %s/%q/%q, want opencode with no config model or effort",
			overridden.LayersBin, overridden.LayersModel, overridden.LayersReasoning)
	}

	saved.DefaultModel = "gpt-z"
	if err := config.SaveModelSettings(saved); err != nil {
		t.Fatalf("SaveModelSettings again: %v", err)
	}
	if got := resolve(); got.layersModel != "gpt-z" {
		t.Errorf("layers model after re-save = %q, want gpt-z", got.layersModel)
	}
}
