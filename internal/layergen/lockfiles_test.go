package layergen

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestIsLockFileMatchesBaseNames(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"package-lock.json", true},
		{"web/app/yarn.lock", true},
		{"services/api/go.sum", true},
		{"crates/core/Cargo.lock", true},
		{"infra/.terraform.lock.hcl", true},
		{"packages.lock.json", true},
		{"Package.resolved", true},
		{"main.go", false},
		{"package.json", false},
		{"package-lock.json.bak", false},
		{"lock.json", false},
		{"docs/go.sum.md", false},
		{"yarn.lock/readme.md", false},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			if got := isLockFile(c.path); got != c.want {
				t.Fatalf("isLockFile(%q) = %v, want %v", c.path, got, c.want)
			}
		})
	}
}

// lockDiff is a diff with one source section and one lockfile section. The
// lockfile's changed line carries a marker that must never reach a model.
const lockMarker = "LOCK_MARKER_42"

const lockDiff = `diff --git a/main.go b/main.go
index 1111111..2222222 100644
--- a/main.go
+++ b/main.go
@@ -1,3 +1,3 @@
 package main
-func value() int { return 1 }
+func value() int { return 2 }
diff --git a/package-lock.json b/package-lock.json
index 3333333..4444444 100644
--- a/package-lock.json
+++ b/package-lock.json
@@ -1,3 +1,3 @@
 {
-  "version": "1.0.0"
+  "version": "` + lockMarker + `"
 }
`

func TestWithoutLockSectionsDropsOnlyLockfiles(t *testing.T) {
	out := withoutLockSections(lockDiff)
	if strings.Contains(out, lockMarker) || strings.Contains(out, "package-lock.json") {
		t.Fatalf("lockfile section survived:\n%s", out)
	}
	if !strings.Contains(out, "diff --git a/main.go b/main.go") || !strings.Contains(out, "func value() int { return 2 }") {
		t.Fatalf("source section must stay intact:\n%s", out)
	}
	if got := lockSectionsOnly(lockDiff); !strings.Contains(got, lockMarker) || strings.Contains(got, "main.go") {
		t.Fatalf("lockSectionsOnly must hold exactly the lockfile section:\n%s", got)
	}
}

// recordingRunner remembers every prompt it was sent. Calls run concurrently,
// so the record is guarded.
type recordingRunner struct {
	mu      sync.Mutex
	prompts []string
}

func (r *recordingRunner) Run(_ context.Context, prompt string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prompts = append(r.prompts, prompt)
	return `{"schemaVersion":2,"candidates":[],"empty":true}`, nil
}

// The review and security passes, the describe context and the file index
// never carry lockfile text. A layer holding only lockfiles makes no call,
// and coverage does not count the lockfile as missing.
func TestModelPayloadsNeverCarryLockfileText(t *testing.T) {
	p := NewPipeline(Options{})
	st, rc, m, err := p.stageInputsFromRaw(fixtureDiff + lockSectionsAfterFixture())
	if err != nil {
		t.Fatal(err)
	}
	defer st.remove()
	p.reviewCtx, p.manifest, p.reg = rc, m, buildEvidenceRegistry(rc)
	hydrated, err := HydrateLayersJSON(m, GroupingOutput{Layers: []GroupingLayer{
		{Title: "Entry", Files: []GroupingFile{{ID: "file-1"}}},
		{Title: "Deletion", Files: []GroupingFile{{ID: "file-2"}}},
		{Title: "Locks", Files: []GroupingFile{{ID: "file-3"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(hydrated)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.stageLayerContext(st, encoded); err != nil {
		t.Fatal(err)
	}

	runner := &recordingRunner{}
	if _, covered, err := p.collectLayerCandidates(context.Background(), runner, st, PassReview, reviewPrompt); err != nil {
		t.Fatalf("review: %v", err)
	} else if covered != 2 {
		t.Fatalf("review covered %d files, want the two source files", covered)
	}
	if _, _, err := p.collectLayerCandidates(context.Background(), runner, st, PassSecurity, securityPrompt); err != nil {
		t.Fatalf("security: %v", err)
	}
	for _, prompt := range runner.prompts {
		if strings.Contains(prompt, lockMarker) {
			t.Fatal("a review or security prompt carries lockfile text")
		}
		if strings.Contains(prompt, `"layerId":3`) {
			t.Fatal("the lockfile-only layer must make no call")
		}
	}
	if len(runner.prompts) != 2 {
		t.Fatalf("calls = %d, want one per pass for the two source layers' records", len(runner.prompts))
	}

	for name, body := range map[string]string{
		"review.diff":     readStaged(t, st, "review.diff"),
		"file-index.json": readStaged(t, st, "file-index.json"),
	} {
		if strings.Contains(body, lockMarker) {
			t.Fatalf("staged %s carries lockfile text", name)
		}
	}
	if !strings.Contains(readStaged(t, st, "file-index.json"), `"path":"package-lock.json"`) {
		t.Fatal("the file index must still list the lockfile for layering")
	}

	desc, _, _ := describeContextJSON(st.DiffText, m, hydrated)
	if strings.Contains(string(desc), lockMarker) {
		t.Fatal("describe context carries lockfile text")
	}
}

// lockSectionsAfterFixture is the lockDiff lockfile section alone, appended
// to the fixture so the fixture's own file IDs stay as they are.
func lockSectionsAfterFixture() string {
	return lockSectionsOnly(lockDiff)
}

func readStaged(t *testing.T, st stagedRun, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(st.InputsDir, name))
	if err != nil {
		t.Fatalf("read staged %s: %v", name, err)
	}
	return string(raw)
}
