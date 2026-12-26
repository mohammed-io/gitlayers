package layergen

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBatchBudgetForWindowFollowsTheModelWindow(t *testing.T) {
	cases := []struct {
		name   string
		window int
		known  bool
		want   int
	}{
		{"unknown window keeps the default", 0, false, batchBudgetDefault},
		{"window of 1M tokens gets the hard maximum", 1_000_000, true, batchBudgetMax},
		{"window of 500k tokens gets the hard maximum", 500_000, true, batchBudgetMax},
		{"window just under 500k keeps the default", 499_999, true, batchBudgetDefault},
		{"window of 200k keeps the default", 200_000, true, batchBudgetDefault},
		{"window of 100k scales down in proportion", 100_000, true, batchBudgetDefault / 2},
		{"tiny window is floored", 1_000, true, batchBudgetFloor},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := batchBudgetForWindow(c.window, c.known); got != c.want {
				t.Fatalf("budget = %d, want %d", got, c.want)
			}
		})
	}
}

// Stdin harnesses are guarded at maxStdinPromptBytes, so the hard maximum is
// clamped to that minus the template overhead; the clamp is what the review
// pass batches under.
func TestReviewBudgetClampsToTheHarnessInputCap(t *testing.T) {
	model := "budget-clamp-model"
	recordContextWindow("codex", model, 1_000_000)
	budget, window, known := reviewBatchBudget(RunnerConfig{Bin: "codex", Model: model})
	if !known || window != 1_000_000 {
		t.Fatalf("window = %d known=%v, want the remembered 1000000", window, known)
	}
	if want := maxStdinPromptBytes - promptOverheadBytes; budget != want {
		t.Fatalf("budget = %d, want the stdin cap %d", budget, want)
	}
	if budget+promptOverheadBytes > maxStdinPromptBytes {
		t.Fatal("records plus template overhead must stay under the stdin guard")
	}
}

// A window learned from an ACP usage_update notification drives the budget
// of later review passes for the same harness and model.
func TestUsageUpdateTeachesTheBatchBudget(t *testing.T) {
	model := "budget-acp-model"
	conn := &acpConn{}
	conn.setWindowIdentity(harnessName("claude"), model)
	conn.handleNotification(acpMessage{
		Method: "session/update",
		Params: json.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"usage_update","used":1200,"size":500000}}`),
	})
	window, known := knownContextWindow("claude", model)
	if !known || window != 500_000 {
		t.Fatalf("remembered window = %d known=%v, want 500000", window, known)
	}
	budget, _, _ := reviewBatchBudget(RunnerConfig{Bin: "claude", Model: model})
	if want := maxStdinPromptBytes - promptOverheadBytes; budget != want {
		t.Fatalf("claude budget = %d, want the stdin-clamped maximum %d", budget, want)
	}
}

func TestUsageUpdateWithoutIdentityOrSizeIsIgnored(t *testing.T) {
	conn := &acpConn{}
	conn.handleNotification(acpMessage{
		Method: "session/update",
		Params: json.RawMessage(`{"update":{"sessionUpdate":"usage_update","size":300000}}`),
	})
	conn.setWindowIdentity("opencode", "budget-ignored-model")
	conn.handleNotification(acpMessage{
		Method: "session/update",
		Params: json.RawMessage(`{"update":{"sessionUpdate":"usage_update"}}`),
	})
	if _, known := knownContextWindow("opencode", "budget-ignored-model"); known {
		t.Fatal("a usage update without a size must not be remembered")
	}
}

func TestPackLayerBatchesFillsCallsUpToBudget(t *testing.T) {
	batches := []layerJSONLBatch{
		fakeBatch(1, 100), fakeBatch(1, 100), fakeBatch(2, 100),
		fakeBatch(3, 300), fakeBatch(3, 50),
	}
	calls := packLayerBatches(batches, 384)
	if len(calls) != 2 {
		t.Fatalf("calls = %d, want 2 (300 bytes, then 300+50)", len(calls))
	}
	if len(calls[0].JSONL) != 300 || len(calls[1].JSONL) != 350 {
		t.Fatalf("call sizes = %d and %d, want 300 and 350", len(calls[0].JSONL), len(calls[1].JSONL))
	}
	for i, c := range calls {
		if len(c.JSONL) > 384 {
			t.Fatalf("call %d is %d bytes, over the 384-byte budget", i, len(c.JSONL))
		}
	}
}

// A batch larger than the budget is never divided by packing: it goes out
// whole, alone. buildLayerJSONLBatches is the only place a layer is split.
func TestPackLayerBatchesNeverDividesABatch(t *testing.T) {
	oversized := fakeBatch(4, 400)
	calls := packLayerBatches([]layerJSONLBatch{fakeBatch(1, 50), oversized, fakeBatch(2, 50)}, 384)
	if len(calls) != 3 {
		t.Fatalf("calls = %d, want 3: the oversized batch cannot share a call", len(calls))
	}
	if string(calls[1].JSONL) != string(oversized.JSONL) {
		t.Fatal("the oversized batch must reach its call intact")
	}
}

// Packed calls keep every record, the layer each record names, and the
// union of their evidence and files; a call of several layers says so.
func TestPackLayerBatchesKeepsRecordsAndUnionsEvidence(t *testing.T) {
	first, second := fakeBatch(1, 40), fakeBatch(2, 40)
	first.Evidence, second.Evidence = map[string]bool{"e-1": true}, map[string]bool{"e-2": true}
	first.Files, second.Files = map[string]bool{"file-1": true}, map[string]bool{"file-2": true}
	calls := packLayerBatches([]layerJSONLBatch{first, second}, 384)
	if len(calls) != 1 {
		t.Fatalf("calls = %d, want both small layers in one call", len(calls))
	}
	c := calls[0]
	if string(c.JSONL) != string(first.JSONL)+string(second.JSONL) {
		t.Fatal("packed records must keep their order and bytes")
	}
	if !c.Evidence["e-1"] || !c.Evidence["e-2"] || !c.Files["file-1"] || !c.Files["file-2"] {
		t.Fatalf("packed call lost evidence or files: %+v %+v", c.Evidence, c.Files)
	}
	if c.Title != "Layer 1 +1 layers" {
		t.Fatalf("title = %q, want the first layer's title with the count of the others", c.Title)
	}
}

// probeRunner tracks how many of its calls are in flight at once. Each call
// answers with reply(prompt) after its own delay.
type probeRunner struct {
	probe *callProbe
	reply func(prompt string) (string, time.Duration)
}

type callProbe struct {
	mu     sync.Mutex
	active int
	peak   int
}

func (r probeRunner) Run(_ context.Context, prompt string) (string, error) {
	r.probe.mu.Lock()
	r.probe.active++
	if r.probe.active > r.probe.peak {
		r.probe.peak = r.probe.active
	}
	r.probe.mu.Unlock()
	defer func() {
		r.probe.mu.Lock()
		r.probe.active--
		r.probe.mu.Unlock()
	}()
	out, delay := r.reply(prompt)
	time.Sleep(delay)
	return out, nil
}

// candidateReply answers with one finding citing evidence. Findings with the
// same kind, evidence and line are one root cause, so callers vary evidence.
// A zero line leaves the finding unpinned to a changed line.
func candidateReply(title, evidence string, line int) string {
	pinned := ""
	if line != 0 {
		pinned = `,"primaryLine":` + strconv.Itoa(line)
	}
	return `{"schemaVersion":2,"candidates":[{"kind":"correctness","severity":"major","confidence":"high","title":"` + title + `","detail":"When the caller enters x, the changed code returns y instead of z. Fix the branch.","primaryEvidence":"` + evidence + `"` + pinned + `}]}`
}

// stageTwoLayers stages the two-layer grouping of the fixture diff, the
// layering output the review pass reads its context from.
func stageTwoLayers(t *testing.T, p *Pipeline, st stagedRun) {
	t.Helper()
	hydrated, err := HydrateLayersJSON(p.manifest, GroupingOutput{Layers: []GroupingLayer{
		{Title: "Entry", Files: []GroupingFile{{ID: "file-1"}}},
		{Title: "Deletion", Files: []GroupingFile{{ID: "file-2"}}},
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
}

// reviewPipeline stages the fixture diff so the review validation registry
// knows its evidence IDs.
func reviewPipeline(t *testing.T, progress func(string)) (*Pipeline, stagedRun) {
	t.Helper()
	p := NewPipeline(Options{Progress: progress, OutDir: t.TempDir()})
	st, rc, m, err := p.stageInputsFromRaw(fixtureDiff)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.remove)
	p.reviewCtx, p.manifest, p.reg = rc, m, buildEvidenceRegistry(rc)
	p.snapshot = RunSnapshot{RunID: "review-test-run"}
	if err := os.MkdirAll(p.runArtifactDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	return p, st
}

// callsFor makes one review call per name; each call's records carry the name
// so the fake runner can tell the calls apart.
func callsFor(names ...string) []layerJSONLBatch {
	calls := make([]layerJSONLBatch, 0, len(names))
	for i, name := range names {
		calls = append(calls, layerJSONLBatch{
			LayerID: i + 1, Title: name, Part: i + 1,
			JSONL:    []byte(`{"call":"` + name + `"}` + "\n"),
			Evidence: map[string]bool{"e-1": true},
			Files:    map[string]bool{"file-1": true},
		})
	}
	return calls
}

// The review pass keeps at most two calls in flight, and merges their answers
// in call order even when they finish out of order.
func TestReviewCallsRunTwoAtATimeAndMergeInCallOrder(t *testing.T) {
	p, st := reviewPipeline(t, nil)
	delays := map[string]time.Duration{
		"alpha": 80 * time.Millisecond, "beta": 5 * time.Millisecond,
		"gamma": 40 * time.Millisecond, "delta": 5 * time.Millisecond,
	}
	// alpha and beta answer with findings on different evidence; gamma and
	// delta answer empty. beta finishes first, yet alpha merges first.
	evidence := map[string]string{"alpha": "e-1", "beta": "e-3"}
	probe := &callProbe{}
	runner := probeRunner{probe: probe, reply: func(prompt string) (string, time.Duration) {
		for name, delay := range delays {
			if !strings.Contains(prompt, `"call":"`+name+`"`) {
				continue
			}
			if ev, ok := evidence[name]; ok {
				return candidateReply(name+" finding", ev, lineFor(name)), delay
			}
			return `{"schemaVersion":2,"candidates":[],"empty":true}`, delay
		}
		return `{"schemaVersion":2,"candidates":[],"empty":true}`, 0
	}}

	calls := callsFor("alpha", "beta", "gamma", "delta")
	calls[1].Evidence = map[string]bool{"e-3": true}
	cands, covered, err := p.collectLayerCandidatesPerCall(context.Background(), runner, st, PassReview, reviewPrompt, "review", calls)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if probe.peak != layerCallConcurrency || layerCallConcurrency != 2 {
		t.Fatalf("peak in-flight calls = %d, want exactly 2", probe.peak)
	}
	if covered != 1 {
		t.Fatalf("covered files = %d, want 1", covered)
	}
	var titles []string
	for _, c := range cands {
		titles = append(titles, c.Title)
	}
	if got, want := strings.Join(titles, ","), "alpha finding,beta finding"; got != want {
		t.Fatalf("merged order = %q, want %q", got, want)
	}
}

// A call that cites evidence outside its own records is rejected, and the
// pass only fails when no call answered.
func TestReviewCallRejectsEvidenceItWasNotShown(t *testing.T) {
	p, st := reviewPipeline(t, nil)
	runner := probeRunner{probe: &callProbe{}, reply: func(string) (string, time.Duration) {
		return candidateReply("off-batch", "e-3", 0), 0
	}}
	calls := callsFor("only")
	calls[0].Evidence = map[string]bool{"e-1": true}
	cands, _, err := p.collectLayerCandidatesPerCall(context.Background(), runner, st, PassReview, reviewPrompt, "review", calls)
	if len(cands) != 0 || err == nil {
		t.Fatalf("candidates=%d err=%v, want the call rejected and the pass failed", len(cands), err)
	}
}

// The batching decision is visible: the progress line names the budget and
// the window it came from.
func TestReviewPassReportsItsBatchBudgetAndWindow(t *testing.T) {
	model := "budget-progress-model"
	recordContextWindow("codex", model, 300_000)
	var mu sync.Mutex
	var lines []string
	p, st := reviewPipeline(t, func(msg string) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, msg)
	})
	stageTwoLayers(t, p, st)
	runner := windowRunner{bin: "codex", model: model}
	if _, _, err := p.collectLayerCandidates(context.Background(), runner, st, PassReview, reviewPrompt); err != nil {
		t.Fatalf("collect: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := "review batching: up to 384 KiB of records per call (context window 300000 tokens)"
	if !containsLine(lines, want) {
		t.Fatalf("progress lines %q lack %q", lines, want)
	}
}

// windowRunner is a non-harness runner that reports the harness it stands for,
// so its batching uses that harness's remembered window.
type windowRunner struct{ bin, model string }

func (r windowRunner) Run(context.Context, string) (string, error) {
	return `{"schemaVersion":2,"candidates":[],"empty":true}`, nil
}
func (r windowRunner) unwrap() AgentRunner { return RunnerConfig{Bin: r.bin, Model: r.model} }

func containsLine(lines []string, want string) bool {
	for _, l := range lines {
		if l == want {
			return true
		}
	}
	return false
}

func fakeBatch(layerID, size int) layerJSONLBatch {
	title := "Layer " + string(rune('0'+layerID))
	return layerJSONLBatch{
		LayerID: layerID, Title: title, Part: 1,
		JSONL:    []byte(strings.Repeat("x", size)),
		Evidence: map[string]bool{},
		Files:    map[string]bool{},
	}
}

// lineFor pins alpha's finding to its changed line; beta's stays unpinned
// because its evidence has no line 3.
func lineFor(name string) int {
	if name == "alpha" {
		return 3
	}
	return 0
}
