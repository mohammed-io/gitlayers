package layergen

import (
	"strings"
	"testing"
)

// The rendered security prompt must tell the reviewer to spot supply-chain
// attacks, cover CI and what CI calls, and stay quiet about routine changes.
func TestSecurityPromptCoversSupplyChainAndCI(t *testing.T) {
	prompt := strings.Join(strings.Fields(renderPrompt(securityPrompt, map[string]string{"__LAYER_JSONL__": "{}"})), " ")
	for _, want := range []string{
		"an attack being introduced by this very diff",
		"CI workflows, and everything CI calls",
		"runs on install or build",
		"downloaded and then executed without a pinned digest",
		"instead of a full commit or digest",
		"pull_request_target",
		"wider token permissions",
		"in ANY changed file",
		"no working exploit is needed",
		"Stay quiet about safe changes",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("security prompt misses %q", want)
		}
	}
}

// Both passes ask a person only under the strict rule, and report one root
// cause once.
func TestReviewPromptsLimitQuestionsAndDuplicates(t *testing.T) {
	for name, tmpl := range map[string]string{"security": securityPrompt, "review": reviewPrompt} {
		prompt := strings.Join(strings.Fields(tmpl), " ")
		for _, want := range []string{
			"only when ALL three hold",
			"harm that is hard to undo",
			"is NOT a question, however severe",
			"Report each root cause once",
		} {
			if !strings.Contains(prompt, want) {
				t.Errorf("%s prompt misses %q", name, want)
			}
		}
	}
}
