package layergen

import (
	"strings"
	"testing"

	"github.com/mohammed-io/letsreview/internal/changestack"
)

// A tool that reads files is given the layer by reference only; one that
// cannot gets the diff inline.
func TestLayerDiagramsPromptReferencesFiles(t *testing.T) {
	files := []changestack.File{{Path: "a.go", Diff: "+unique-changed-line"}}
	for bin, inline := range map[string]bool{"claude": false, "codex": true} {
		prompt, err := LayerDiagramsPrompt(bin, 1, files, t.TempDir(), "", false)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(prompt, "unique-changed-line"); got != inline {
			t.Errorf("%s: diff inline = %v, want %v", bin, got, inline)
		}
	}
}
