package layergen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mohammed-io/letsreview/internal/changestack"
)

// Every prompt asks for readable text, and the on-demand draw also says what
// the project is.
func TestPromptsAskForReadableTextInProjectTerms(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("Parcel tracker for couriers.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	draw := func(engineer bool) string {
		prompt, err := LayerDiagramsPrompt("codex", 1, []changestack.File{{Path: "a.go", Diff: "+x"}}, t.TempDir(), ProjectContext(repo), engineer)
		if err != nil {
			t.Fatal(err)
		}
		return prompt
	}
	for name, prompt := range map[string]string{"pass": renderPrompt(describePrompt, nil), "draw": draw(true), "plain draw": draw(false)} {
		if !strings.Contains(prompt, "Flesch reading ease of 65") || !strings.Contains(prompt, "talk to a teammate") {
			t.Errorf("%s prompt lacks the writing rules", name)
		}
	}
	const audience = "new engineer who just joined"
	if !strings.Contains(draw(true), audience) || strings.Contains(draw(false), audience) {
		t.Error("the engineer rules must follow the switch")
	}
	if !strings.Contains(draw(true), "Parcel tracker for couriers.") {
		t.Error("draw prompt lacks the project's description")
	}
}

func TestEngineerRulesFollowEachPassSetting(t *testing.T) {
	unset := Options{}
	set := Options{Engineer: map[PassName]bool{PassLayers: false, PassSecurity: true}}
	for _, tc := range []struct {
		options Options
		pass    PassName
		want    bool
	}{
		{unset, PassLayers, true}, {unset, PassDescribe, true}, {unset, PassDiagrams, true},
		{unset, PassSecurity, false}, {unset, PassReview, false},
		{set, PassLayers, false}, {set, PassSecurity, true}, {set, PassSecuritySecond, true},
	} {
		p := &Pipeline{opts: tc.options}
		prompt := p.addressed(tc.pass, renderPrompt(describePrompt, nil))
		if got := strings.Contains(prompt, "new engineer who just joined"); got != tc.want {
			t.Errorf("%s with %v: engineer rules = %v, want %v", tc.pass, tc.options.Engineer, got, tc.want)
		}
	}
}

func TestProjectContextStaysInTheRepository(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(repo, "README.md")); err != nil {
		t.Fatal(err)
	}
	if got := ProjectContext(repo); got != "" {
		t.Fatalf("read through a link: %q", got)
	}
}
