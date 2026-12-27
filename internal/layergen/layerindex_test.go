package layergen

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// syntheticFiles builds n manifest files spread over directories, each with
// one added hunk and one test-only hunk, like a large branch-wide change.
func syntheticFiles(n int) []ManifestFile {
	files := make([]ManifestFile, 0, n)
	for i := 1; i <= n; i++ {
		path := fmt.Sprintf("pkg%02d/feature%02d/file%05d.go", i%40, i%7, i)
		files = append(files, ManifestFile{
			ID: fmt.Sprintf("file-%d", i), Path: path, Status: "added",
			Added: 3, Deleted: 0,
			Diff:  "diff --git a/" + path + " b/" + path + "\nnew file mode 100644\n+package x",
			Hunks: []ManifestHunk{{Range: [2]int{1, 3}}, {Range: [2]int{10, 12}, TestFile: true}},
		})
	}
	return files
}

// abridgedFilesOut is the parsed shape of an abridged file list.
type abridgedFilesOut struct {
	Note  string         `json:"note"`
	Files []compactEntry `json:"files"`
}

// abridgedDirsOut is the parsed shape of a directory-grouped index.
type abridgedDirsOut struct {
	Note string     `json:"note"`
	Dirs []dirGroup `json:"dirs"`
}

// fileIDsIn returns every file id named in an abridged or grouped index.
func fileIDsIn(t *testing.T, raw string) map[string]int {
	t.Helper()
	ids := map[string]int{}
	var files abridgedFilesOut
	if err := json.Unmarshal([]byte(raw), &files); err == nil && files.Files != nil {
		for _, f := range files.Files {
			ids[f.ID]++
		}
		return ids
	}
	var dirs abridgedDirsOut
	if err := json.Unmarshal([]byte(raw), &dirs); err != nil {
		t.Fatalf("abridged index must parse as JSON: %v\n%.200s", err, raw)
	}
	for _, g := range dirs.Dirs {
		for _, line := range g.Files {
			ids[strings.Fields(line)[0]]++
		}
	}
	return ids
}

func TestAbridgedFilesListEveryFileWithHunks(t *testing.T) {
	files := syntheticFiles(300)
	raw := abridgedFiles("note", files)
	var out abridgedFilesOut
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("abridged list must parse: %v", err)
	}
	if len(out.Files) != len(files) {
		t.Fatalf("abridged list has %d files, want %d", len(out.Files), len(files))
	}
	for i, f := range out.Files {
		if f.ID != files[i].ID || f.Path != files[i].Path || f.Added != 3 {
			t.Fatalf("entry %d = %+v, want the manifest facts", i, f)
		}
		if got := strings.Join(f.Hunks, ","); got != "1-3,10-12t" {
			t.Fatalf("entry %d hunks = %q, want %q", i, got, "1-3,10-12t")
		}
	}
	if strings.Contains(string(raw), `"diff"`) {
		t.Fatal("abridged list must omit diffs")
	}
	if strings.Count(string(raw), "\n") < len(files) {
		t.Fatal("abridged list must hold one entry per line")
	}
}

func TestDirGroupsListEveryFileExactlyOnceAtEveryDepth(t *testing.T) {
	files := syntheticFiles(500)
	for depth := maxDirDepth(files); depth >= 0; depth-- {
		seen := map[string]int{}
		for _, g := range dirGroupsAt(files, depth) {
			for _, line := range g.Files {
				seen[strings.Fields(line)[0]]++
			}
		}
		if len(seen) != len(files) {
			t.Fatalf("depth %d lists %d distinct files, want %d", depth, len(seen), len(files))
		}
		for id, n := range seen {
			if n != 1 {
				t.Fatalf("depth %d lists %s %d times", depth, id, n)
			}
		}
	}
	root := dirGroupsAt(files, 0)
	if len(root) != 1 || root[0].Dir != "." {
		t.Fatalf("depth 0 must collapse to the root group, got %d groups", len(root))
	}
}

func TestLayeringIndexLadderDegradesWithoutDroppingFiles(t *testing.T) {
	files := syntheticFiles(400)
	const ref = "@inputs/" + layeringIndexName
	full := fileIndexJSON(files)
	// Sizes use the same notes the ladder renders, so each budget lands on
	// exactly one rung.
	abridgedRead := abridgedFiles(abridgeNote(ref, false), files)
	abridgedBare := abridgedFiles(abridgeNote("", false), files)
	grouped0 := abridgedDirs(abridgeNote("", true), files, 0)
	if !(len(grouped0) < len(abridgedBare) && len(abridgedBare) < len(full)) {
		t.Fatalf("test setup: want grouped0 < abridged < full, got %d, %d, %d", len(grouped0), len(abridgedBare), len(full))
	}
	claude := RunnerConfig{Bin: "claude", Model: "m"}
	codex := RunnerConfig{Bin: "codex", Model: "m"}
	cases := []struct {
		name      string
		runner    RunnerConfig
		budget    int
		wantRef   bool
		wantGroup bool
	}{
		{"fits inline", codex, len(full), false, false},
		{"claude stages the full index and abridges inline", claude, len(abridgedRead), true, false},
		{"codex abridges inline with no read grant", codex, len(abridgedBare), false, false},
		{"degrades to directory groups", codex, len(grouped0), false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := testStagedRun(t)
			inline, readRef, err := NewPipeline(Options{}).layeringIndexPayload(tc.runner, st, files, tc.budget)
			if err != nil {
				t.Fatal(err)
			}
			if len(inline) > tc.budget {
				t.Fatalf("inline index is %d bytes, over the budget %d", len(inline), tc.budget)
			}
			if tc.name == "fits inline" {
				if inline != string(full) || readRef != "" {
					t.Fatal("an index that fits must ride inline unchanged, with no read grant")
				}
				return
			}
			if got := fileIDsIn(t, inline); len(got) != len(files) {
				t.Fatalf("index lists %d files, want %d", len(got), len(files))
			}
			if tc.wantGroup != strings.Contains(inline, `"dirs"`) {
				t.Fatalf("grouped = %v, want %v", !tc.wantGroup, tc.wantGroup)
			}
			staged := filepath.Join(st.InputsDir, layeringIndexName)
			if tc.wantRef {
				if readRef != ref || !strings.Contains(inline, ref) {
					t.Fatalf("claude must reference the staged index, read=%q", readRef)
				}
				got, err := os.ReadFile(staged)
				if err != nil || string(got) != string(full) {
					t.Fatalf("staged full index missing or altered: %v", err)
				}
				return
			}
			if readRef != "" {
				t.Fatalf("no read grant expected, got %q", readRef)
			}
			if _, err := os.Stat(staged); err == nil {
				t.Fatal("harness without staged reads must not stage the index")
			}
		})
	}
	// A budget that cannot hold even the directory-grouped list fails loudly.
	_, _, err := NewPipeline(Options{}).layeringIndexPayload(codex, testStagedRun(t), files, 16)
	if err == nil {
		t.Fatal("an impossible budget must fail, not drop files")
	}
}

func TestCanReadStagedFilesFollowsCapabilities(t *testing.T) {
	cases := map[string]bool{"agy": true, "claude": true, "codex": false, "opencode": false}
	for bin, want := range cases {
		if got := canReadStagedFiles(RunnerConfig{Bin: bin}); got != want {
			t.Fatalf("canReadStagedFiles(%s) = %v, want %v", bin, got, want)
		}
	}
	if canReadStagedFiles(cannedRunner{cannedLayers}) {
		t.Fatal("test fakes must never take the staged-read path")
	}
}

func TestClaudeStagesOversizedPayloadsAndNoticesOnlyGrantedRefs(t *testing.T) {
	st := testStagedRun(t)
	claude := RunnerConfig{Bin: "claude", Model: "m"}
	big := []byte(strings.Repeat("n", maxInlineSlotBytes+1))
	ref, err := NewPipeline(Options{}).promptPayload(PassDescribe, claude, st, "describe-context.json", big)
	if err != nil {
		t.Fatal(err)
	}
	if ref != "@inputs/describe-context.json" {
		t.Fatalf("claude payload = %q, want a staged reference", ref)
	}
	if got := withFileRefNotice(claude, "BODY", ref); !strings.HasSuffix(got, fileRefNotice) {
		t.Fatal("a granted reference must carry the file-read notice")
	}
	if got := withFileRefNotice(claude, "BODY"); got != "BODY" {
		t.Fatal("no reference in the prompt means no notice")
	}
	if got := withFileRefNotice(RunnerConfig{Bin: "codex"}, "BODY", ref); got != "BODY" {
		t.Fatal("direct delivery must never get the notice")
	}
}

func TestCheckPromptBudgetRefusesOverflow(t *testing.T) {
	claude := RunnerConfig{Bin: "claude", Model: "budget-check"}
	limit := singleCallBudget(claude) + promptOverheadBytes
	if err := checkPromptBudget(claude, strings.Repeat("x", limit)); err != nil {
		t.Fatalf("prompt at the budget must pass: %v", err)
	}
	if err := checkPromptBudget(claude, strings.Repeat("x", limit+1)); err == nil {
		t.Fatal("prompt past the budget must fail")
	}
}

func TestDescribeContextWithinBudgetKeepsEveryFileAndCountsElided(t *testing.T) {
	var raw strings.Builder
	for i := 1; i <= 60; i++ {
		raw.WriteString(diffSection(fmt.Sprintf("pkg/f%02d.go", i), 8))
	}
	m, err := BuildManifest(raw.String())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, mf := range m.Files {
		ids = append(ids, mf.ID)
	}
	hydrated, err := HydrateLayersJSON(m, GroupingOutput{Layers: []GroupingLayer{{
		Title: "Changes", Files: groupingFiles(ids),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	full, withAll, _ := describeContextJSON(raw.String(), m, hydrated)
	budget := len(full) * 3 / 4
	raw2, with, elided := describeContextJSONWithin(raw.String(), m, hydrated, budget)
	if len(raw2) > budget+len("\n]") {
		t.Fatalf("describe context is %d bytes, over the budget %d", len(raw2), budget)
	}
	var entries []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw2, &entries); err != nil {
		t.Fatalf("bounded describe context must parse: %v", err)
	}
	if len(entries) != len(m.Files) {
		t.Fatalf("bounded context lists %d files, want %d", len(entries), len(m.Files))
	}
	if with == 0 || with >= withAll || with+elided != len(m.Files) {
		t.Fatalf("coverage with=%d elided=%d (full run had %d with content, %d files)", with, elided, withAll, len(m.Files))
	}
}

func groupingFiles(ids []string) []GroupingFile {
	out := make([]GroupingFile, 0, len(ids))
	for _, id := range ids {
		out = append(out, GroupingFile{ID: id})
	}
	return out
}

// TestLargeChangeStaysInsideBudgetEndToEnd drives a 2,500-file synthetic
// diff through the whole pipeline with a fake claude-acp harness. Every model
// prompt stays inside the context budget, the layering index lists every
// file, and the full index is staged where the harness can read it.
func TestLargeChangeStaysInsideBudgetEndToEnd(t *testing.T) {
	const files = 2500
	var raw strings.Builder
	for _, mf := range syntheticFiles(files) {
		raw.WriteString("diff --git a/" + mf.Path + " b/" + mf.Path + "\n")
		raw.WriteString("new file mode 100644\n--- /dev/null\n+++ b/" + mf.Path + "\n")
		raw.WriteString("@@ -0,0 +1,3 @@\n+package x\n+// line\n+var v = 1\n")
	}
	diffPath := filepath.Join(t.TempDir(), "large.diff")
	if err := os.WriteFile(diffPath, []byte(raw.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	capture := t.TempDir()
	// Named claude-agent-acp so acpCommand runs the stub itself; any other
	// name would resolve the real adapter from PATH.
	// The assertions are about layering and describe. Security, review, and
	// diagrams are disabled: their canned answers cite one batch's ids and
	// cannot validate against the six batches this change splits into.
	bin := writeFakeACP(t, "claude-agent-acp", capture, []fakeACPCase{
		{"coherent product capabilities", cannedLayers},
		{"writes prose only", cannedDescribe},
	}, "", false)

	if cmd, _, err := acpCommand(RunnerConfig{Bin: bin}); err != nil || cmd != bin {
		t.Fatalf("claude ACP must run the stub, resolved %q (%v)", cmd, err)
	}
	budget := singleCallBudget(RunnerConfig{Bin: bin})
	outcome, err := Generate(context.Background(), Options{
		DiffFile: diffPath,
		OutDir:   filepath.Join(t.TempDir(), "out"),
		Bin:      bin,
		Timeout:  time.Minute,
		DisabledPasses: map[PassName]bool{
			PassSecurity: true,
			PassReview:   true,
			PassDiagrams: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Result.LayersPath == "" {
		t.Fatal("layering must produce artifacts for a large change")
	}

	calls, err := os.ReadFile(filepath.Join(capture, "calls.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var layering string
	for _, prompt := range strings.Split(string(calls), "\n---CALL---\n") {
		if len(prompt) > budget+promptOverheadBytes {
			t.Fatalf("a model prompt is %d bytes, over the budget %d", len(prompt), budget+promptOverheadBytes)
		}
		if strings.Contains(prompt, "coherent product capabilities") {
			layering = prompt
		}
	}
	if layering == "" {
		t.Fatal("no layering prompt was captured")
	}
	for i := 1; i <= files; i++ {
		id := fmt.Sprintf(`"id":"file-%d"`, i)
		if !strings.Contains(layering, id) {
			t.Fatalf("layering prompt does not list %s", id)
		}
	}
	refs, err := os.ReadFile(filepath.Join(capture, "refs.txt"))
	if err != nil {
		t.Fatalf("the staged full index must be readable by the harness: %v", err)
	}
	// The staged full describe context keeps the last file's hunk sketch,
	// which the abridged inline context drops.
	lastSketch := regexp.MustCompile(fmt.Sprintf(`"id":"file-%d","layer":\d+,"layerTitle":[^\n]*"hunks":\[\{`, files))
	if !lastSketch.Match(refs) {
		t.Fatal("the staged full describe context must carry every file's hunk sketch")
	}
	if !strings.Contains(string(refs), `"path":"pkg`) || !strings.Contains(string(refs), `"diff":`) {
		t.Fatal("the staged full layering index must carry every file's diff")
	}
}

// permissionChoice answers one session/request_permission for a tool call
// of kind and returns the option id the client selected. It runs the real
// handler against an in-memory pipe; no adapter process is involved.
func permissionChoice(t *testing.T, kind string) string {
	t.Helper()
	r, w := io.Pipe()
	conn := &acpConn{stdin: w}
	params := map[string]json.RawMessage{
		"toolCall": json.RawMessage(`{"kind":"` + kind + `"}`),
		"options": json.RawMessage(`[{"optionId":"allow","kind":"allow_once"},` +
			`{"optionId":"deny","kind":"reject_once"}]`),
	}
	go conn.handlePermissionRequest(json.RawMessage(`7`), params)
	var reply struct {
		Result struct {
			Outcome struct {
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		} `json:"result"`
	}
	if err := json.NewDecoder(r).Decode(&reply); err != nil {
		t.Fatalf("permission reply: %v", err)
	}
	return reply.Result.Outcome.OptionID
}

// The staged-read policy rests on this: read and search requests are
// allowed, everything else (execute, edit) is rejected.
func TestPermissionPolicyAllowsReadsOnly(t *testing.T) {
	want := map[string]string{"read": "allow", "search": "allow", "think": "allow", "execute": "deny", "edit": "deny"}
	for kind, optionID := range want {
		if got := permissionChoice(t, kind); got != optionID {
			t.Fatalf("permission for %s chose %q, want %q", kind, got, optionID)
		}
	}
}

func TestDescribeContextAbridgesWithStagedFullContextWhenReadable(t *testing.T) {
	var raw strings.Builder
	for i := 1; i <= 60; i++ {
		raw.WriteString(diffSection(fmt.Sprintf("pkg/f%02d.go", i), 8))
	}
	m, err := BuildManifest(raw.String())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, mf := range m.Files {
		ids = append(ids, mf.ID)
	}
	hydrated, err := HydrateLayersJSON(m, GroupingOutput{Layers: []GroupingLayer{{Title: "Changes", Files: groupingFiles(ids)}}})
	if err != nil {
		t.Fatal(err)
	}
	full, _, _ := describeContextJSON(raw.String(), m, hydrated)
	budget := len(full) / 4
	claude := RunnerConfig{Bin: "claude", Model: "m"}
	codex := RunnerConfig{Bin: "codex", Model: "m"}

	st := testStagedRun(t)
	inline, readRef, _, _, err := NewPipeline(Options{}).describeContextPayload(claude, st, raw.String(), m, hydrated, budget)
	if err != nil {
		t.Fatal(err)
	}
	if readRef != "@inputs/"+describeContextName || !strings.Contains(inline, "Full context: @inputs/"+describeContextName+"\n") {
		t.Fatalf("readable harness must reference the staged full context, read=%q", readRef)
	}
	got, err := os.ReadFile(filepath.Join(st.InputsDir, describeContextName))
	if err != nil || string(got) != string(full) {
		t.Fatalf("staged full describe context missing or altered: %v", err)
	}
	if len(inline) > budget+len(describeAbridgeNote(readRef))+8 {
		t.Fatalf("abridged context is %d bytes, over the budget %d", len(inline), budget)
	}
	for _, id := range ids {
		if !strings.Contains(inline, `"id":"`+id+`"`) {
			t.Fatalf("abridged describe context drops %s", id)
		}
	}

	st = testStagedRun(t)
	inline, readRef, with, elided, err := NewPipeline(Options{}).describeContextPayload(codex, st, raw.String(), m, hydrated, budget)
	if err != nil {
		t.Fatal(err)
	}
	if readRef != "" || strings.Contains(inline, "@inputs/") {
		t.Fatal("a harness without staged reads must get no reference")
	}
	if _, err := os.Stat(filepath.Join(st.InputsDir, describeContextName)); err == nil {
		t.Fatal("a harness without staged reads must not stage the full context")
	}
	if with+elided != len(m.Files) || elided == 0 {
		t.Fatalf("inline coverage with=%d elided=%d over %d files", with, elided, len(m.Files))
	}
}
