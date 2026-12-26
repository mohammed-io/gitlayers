package layergen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mohammed-io/letsreview/internal/changestack"
)

// textlessDiff mixes a plain text file with the entries that carry no text
// hunks or whose names git writes specially: a binary file with a space in
// its name, a mode-only change, and a text file whose +++ name carries git's
// trailing tab.
const textlessDiff = "diff --git a/src/app.go b/src/app.go\n" +
	"--- a/src/app.go\n+++ b/src/app.go\n@@ -1 +1 @@\n-old\n+new\n" +
	"diff --git a/assets/a b.png b/assets/a b.png\n" +
	"new file mode 100644\nindex 0000000..1111111\n" +
	"Binary files /dev/null and b/assets/a b.png differ\n" +
	"diff --git a/run.sh b/run.sh\nold mode 100644\nnew mode 100755\n" +
	"diff --git a/dir/expo-symbol 2.svg b/dir/expo-symbol 2.svg\n" +
	"new file mode 100644\n--- /dev/null\n+++ b/dir/expo-symbol 2.svg\t\n" +
	"@@ -0,0 +1 @@\n+<svg/>\n"

// layerDocFor puts every manifest file of raw into one layer, plus one
// member the diff does not contain at all.
func layerDocFor(t *testing.T, raw string) LayerContextDoc {
	t.Helper()
	m, err := BuildManifest(raw)
	if err != nil {
		t.Fatalf("BuildManifest: %v", err)
	}
	layer := LayerContextLayer{ID: 1, Title: "All changes"}
	for _, mf := range m.Files {
		layer.Files = append(layer.Files, LayerContextFile{ID: mf.ID, Path: mf.Path, Status: mf.Status})
	}
	layer.Files = append(layer.Files, LayerContextFile{ID: "file-99", Path: "gone/missing.txt", Status: "modified"})
	return LayerContextDoc{Layers: []LayerContextLayer{layer}}
}

func decodeLayerRecords(t *testing.T, batches []layerJSONLBatch) []layerHunkRecord {
	t.Helper()
	var out []layerHunkRecord
	for _, b := range batches {
		for _, line := range strings.Split(strings.TrimSuffix(string(b.JSONL), "\n"), "\n") {
			var rec layerHunkRecord
			if err := json.Unmarshal([]byte(line), &rec); err != nil {
				t.Fatalf("invalid JSONL record %q: %v", line, err)
			}
			out = append(out, rec)
		}
	}
	return out
}

func TestLayerBatchesListFilesWithoutTextHunksInsteadOfFailing(t *testing.T) {
	batches, err := buildLayerJSONLBatches(textlessDiff, layerDocFor(t, textlessDiff), &ReviewContext{}, maxLayerBatchBytes)
	if err != nil {
		t.Fatalf("buildLayerJSONLBatches failed on textless entries: %v", err)
	}
	records := decodeLayerRecords(t, batches)
	byPath := map[string][]layerHunkRecord{}
	for _, rec := range records {
		byPath[rec.Path] = append(byPath[rec.Path], rec)
	}
	for _, path := range []string{"src/app.go", "assets/a b.png", "run.sh", "dir/expo-symbol 2.svg", "gone/missing.txt"} {
		if len(byPath[path]) == 0 {
			t.Errorf("no record lists %q", path)
		}
	}
	for _, path := range []string{"assets/a b.png", "run.sh", "gone/missing.txt"} {
		for _, rec := range byPath[path] {
			if !strings.HasSuffix(rec.HunkID, "-meta") {
				t.Errorf("%s: hunkId %q, want a metadata record", path, rec.HunkID)
			}
		}
	}
	if got := byPath["gone/missing.txt"]; len(got) == 1 && !strings.Contains(got[0].Diff, "no text hunks") {
		t.Errorf("missing member diff = %q, want the no-text-hunks marker", got[0].Diff)
	}
}

func TestLayerBatchesCarrySpacedNameHunkContent(t *testing.T) {
	batches, err := buildLayerJSONLBatches(textlessDiff, layerDocFor(t, textlessDiff), &ReviewContext{}, maxLayerBatchBytes)
	if err != nil {
		t.Fatalf("buildLayerJSONLBatches: %v", err)
	}
	for _, rec := range decodeLayerRecords(t, batches) {
		if rec.Path != "dir/expo-symbol 2.svg" {
			continue
		}
		if !strings.HasSuffix(rec.HunkID, "-hunk-1") {
			t.Errorf("hunkId = %q, want -hunk-1", rec.HunkID)
		}
		if !strings.Contains(rec.Content, "<svg/>") {
			t.Errorf("content = %q, want the added svg line", rec.Content)
		}
	}
}

// Files that fit the budget keep their content; the budget only elides the
// rest. Files are kept in diff order, so the first ones fit and the last ones
// are omitted with an explicit marker.
func TestBoundedDiffKeepsWhatFitsAndElidesTheRest(t *testing.T) {
	var b strings.Builder
	for _, name := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
		b.WriteString("diff --git a/" + name + " b/" + name + "\n--- a/" + name + "\n+++ b/" + name + "\n")
		b.WriteString("@@ -0,0 +1,20 @@\n")
		for i := 0; i < 20; i++ {
			b.WriteString("+" + strings.Repeat("x", 40) + "\n")
		}
	}
	raw := b.String()
	// Each section is about 900 bytes: budget fits the first two whole and
	// cuts the third at a line boundary.
	bounded := string(boundDiff([]byte(raw), 2000, 0))

	rc := BuildReviewContext(raw, DefaultContextBudget)
	rc.recordContentCoverage([]byte(raw), []byte(bounded))
	coverage := map[string]string{}
	for _, f := range rc.Files {
		coverage[f.Path] = f.ContentCoverage
	}
	if coverage["a.txt"] != "full" || coverage["b.txt"] != "full" {
		t.Errorf("leading files coverage = %q/%q, want full/full", coverage["a.txt"], coverage["b.txt"])
	}
	if coverage["d.txt"] != "omitted" {
		t.Errorf("trailing file coverage = %q, want omitted", coverage["d.txt"])
	}
	withContent, elided := reviewContextCoverage(rc)
	if withContent == 0 || elided == 0 {
		t.Errorf("coverage = %d with content, %d elided; want some of each", withContent, elided)
	}
}

// The layer handoff must resolve the same content for a spaced name the
// manifest reports, so the file is not marked elided.
func TestLayerContextResolvesSpacedNameContent(t *testing.T) {
	m, err := BuildManifest(textlessDiff)
	if err != nil {
		t.Fatalf("BuildManifest: %v", err)
	}
	hydrated, err := changestack.LoadLayersJSONReader(`{"layers":[{"id":1,"title":"All","files":[{"path":"dir/expo-symbol 2.svg","status":"added"}]}]}`)
	if err != nil {
		t.Fatalf("LoadLayersJSONReader: %v", err)
	}
	doc := BuildLayerContext(textlessDiff, m, hydrated)
	f := doc.Layers[0].Files[0]
	if f.Elided || !strings.Contains(f.Content, "<svg/>") {
		t.Errorf("spaced-name member elided=%v content=%q, want its diff section", f.Elided, f.Content)
	}
}
