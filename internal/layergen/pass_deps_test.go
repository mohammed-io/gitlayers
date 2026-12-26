package layergen

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/mohammed-io/letsreview/internal/changestack"
)

// httpLockSection is a package-lock change that adds a plain-HTTP source on
// line 22 of the new file.
const httpLockSection = `diff --git a/package-lock.json b/package-lock.json
--- a/package-lock.json
+++ b/package-lock.json
@@ -20,5 +20,5 @@
     "node_modules/left-pad": {
-      "version": "1.3.0",
-      "resolved": "https://registry.npmjs.org/left-pad/-/left-pad-1.3.0.tgz"
+      "version": "1.3.0",
+      "resolved": "http://registry.npmjs.org/left-pad/-/left-pad-1.3.0.tgz"
     },
`

// dependencyPipeline stages the fixture diff plus the given lockfile section
// and points the pipeline's run directory at a temp dir.
func dependencyPipeline(t *testing.T, lockSection string) (*Pipeline, stagedRun) {
	t.Helper()
	p := NewPipeline(Options{OutDir: t.TempDir()})
	st, rc, m, err := p.stageInputsFromRaw(fixtureDiff + lockSection)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.remove)
	p.reviewCtx, p.manifest, p.reg = rc, m, buildEvidenceRegistry(rc)
	p.snapshot = RunSnapshot{RunID: "deps-test-run"}
	if err := os.MkdirAll(p.runArtifactDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	return p, st
}

// A changed lockfile's signals reach the merged findings on their own line,
// labelled as dependency findings with a stable ID.
func TestDepsPassPublishesLabelledFindingsIntoMergedFindings(t *testing.T) {
	p, st := dependencyPipeline(t, httpLockSection)
	if err := (DepsPass{}).Run(context.Background(), passEnv{p: p, st: st}); err != nil {
		t.Fatalf("deps pass: %v", err)
	}
	raw, err := os.ReadFile(p.runArtifactDir() + "/findings-output.json")
	if err != nil {
		t.Fatalf("merged findings missing: %v", err)
	}
	var merged changestack.FindingsJSON
	if err := json.Unmarshal(raw, &merged); err != nil {
		t.Fatal(err)
	}
	var dep *changestack.Finding
	for i := range merged.Findings {
		if strings.HasPrefix(merged.Findings[i].ID, "DEP-") {
			dep = &merged.Findings[i]
		}
	}
	if dep == nil {
		t.Fatalf("no dependency finding in the merged findings: %+v", merged.Findings)
	}
	if dep.File != "package-lock.json" || dep.Line != 22 || dep.Severity != "major" {
		t.Fatalf("finding = %s line %d %s, want package-lock.json line 22 major", dep.File, dep.Line, dep.Severity)
	}
	if len(dep.Labels) != 1 || dep.Labels[0] != "Dependencies" {
		t.Fatalf("labels = %v, want [Dependencies]", dep.Labels)
	}
	if !strings.HasPrefix(dep.ID, "DEP-") || dep.ID != depFindingID(depFinding{Path: "package-lock.json", Title: dep.Title, Line: 22}) {
		t.Fatalf("ID %q is not the stable ID of the signal", dep.ID)
	}
}

// A change without lockfiles completes at once: no artifact, no finding.
func TestDepsPassCompletesInstantlyWithoutLockfileChange(t *testing.T) {
	p, st := dependencyPipeline(t, "")
	if err := (DepsPass{}).Run(context.Background(), passEnv{p: p, st: st}); err != nil {
		t.Fatalf("deps pass: %v", err)
	}
	if got := p.getResult().DepsPath; got != "" {
		t.Fatalf("deps artifact = %q, want none", got)
	}
	for _, s := range p.Snapshot().Passes {
		if s.Name == PassDeps && s.Status != PassDone {
			t.Fatalf("deps status = %q, want done", s.Status)
		}
	}
}
