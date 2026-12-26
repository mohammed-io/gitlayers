package layergen

import "testing"

// Per-pass effort wins over the shared effort; a pass without its own effort
// inherits the shared one.
func TestRunnersCarryPerPassReasoning(t *testing.T) {
	t.Setenv("REASONING", "env-effort")
	opts := Options{
		Reasoning:       "shared",
		LayersReasoning: "layers-effort",
		ReviewReasoning: "review-effort",
	}
	runners := opts.runners("", "")

	want := map[PassName]string{
		PassLayers:   "layers-effort",
		PassDescribe: "shared",
		PassSecurity: "shared",
		PassReview:   "review-effort",
		PassDiagrams: "shared",
	}
	for pass, effort := range want {
		if got := runners[pass].Reasoning; got != effort {
			t.Errorf("%s reasoning = %q, want %q", pass, got, effort)
		}
	}
}

// With no shared or per-pass effort, the REASONING env still applies.
func TestRunnersFallBackToReasoningEnv(t *testing.T) {
	t.Setenv("REASONING", "env-effort")
	runners := Options{}.runners("", "")
	if got := runners[PassDiagrams].Reasoning; got != "env-effort" {
		t.Errorf("diagrams reasoning = %q, want env-effort", got)
	}
}
