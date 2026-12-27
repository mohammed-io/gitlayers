package layergen

import (
	"fmt"
	"path/filepath"
	"sync"
)

// Review batch sizing follows the model's context window. ACP agents report
// it in session/update "usage_update" notifications (`size`, in tokens):
// claude-agent-acp and codex-acp send it, agy does not. The window is
// remembered per harness and model for the life of the process; a run that
// has not seen one yet uses batchBudgetDefault and never waits for it.
const (
	// batchBudgetDefault is the record budget of one review call when the
	// window is unknown or between batchWindowReference and batchWindowLarge.
	batchBudgetDefault = 384 << 10
	// batchBudgetMax is the hard ceiling of one review call's records.
	batchBudgetMax = 1024 << 10
	// batchWindowLarge is the window at or above which the hard maximum applies.
	batchWindowLarge = 500_000
	// batchWindowReference is the window below which the budget scales down
	// in proportion.
	batchWindowReference = 200_000
	// batchBudgetFloor keeps tiny windows from producing unusable batches.
	batchBudgetFloor = 32 << 10
	// promptOverheadBytes is the room the pass template, the instructions and
	// the file notice take around the records in one rendered prompt.
	promptOverheadBytes = 16 << 10
)

var contextWindows = struct {
	sync.Mutex
	sizes map[string]int
}{sizes: map[string]int{}}

func contextWindowKey(harness, model string) string {
	return harness + "\x00" + model
}

// recordContextWindow remembers the window a harness reported for a model.
// Non-positive sizes are not remembered.
func recordContextWindow(harness, model string, size int) {
	if size <= 0 {
		return
	}
	contextWindows.Lock()
	defer contextWindows.Unlock()
	contextWindows.sizes[contextWindowKey(harness, model)] = size
}

// knownContextWindow returns the remembered window for a harness and model.
func knownContextWindow(harness, model string) (int, bool) {
	contextWindows.Lock()
	defer contextWindows.Unlock()
	size, ok := contextWindows.sizes[contextWindowKey(harness, model)]
	return size, ok
}

// batchBudgetForWindow maps a context window (tokens) to the record budget of
// one review call, in bytes. Windows of 500k tokens and more get the hard
// maximum; 200k to 500k keep the default; below 200k the default scales down
// in proportion, never below batchBudgetFloor. An unknown window gets the
// default.
func batchBudgetForWindow(window int, known bool) int {
	switch {
	case !known || window <= 0:
		return batchBudgetDefault
	case window >= batchWindowLarge:
		return batchBudgetMax
	case window >= batchWindowReference:
		return batchBudgetDefault
	}
	budget := batchBudgetDefault * window / batchWindowReference
	if budget < batchBudgetFloor {
		return batchBudgetFloor
	}
	return budget
}

// capForDelivery bounds a call's records by the harness's input cap for the
// rendered prompt. Stdin delivery is guarded at maxStdinPromptBytes, so the
// records get that minus the template overhead. Attach delivery stages the
// prompt as a file and has no cap here; other runners are not bounded.
func capForDelivery(budget int, runner AgentRunner) int {
	caps, ok := runnerCaps(runner)
	if !ok || caps.PromptDelivery != PromptStdin {
		return budget
	}
	if limit := maxStdinPromptBytes - promptOverheadBytes; budget > limit {
		return limit
	}
	return budget
}

// reviewBatchBudget resolves one review pass's record budget for runner from
// the harness's remembered window, clamped to the harness's input cap. It
// reports the window it used (0 when unknown) for the progress line.
func reviewBatchBudget(runner AgentRunner) (budget int, window int, known bool) {
	harness, model := runnerIdentity(runner)
	window, known = knownContextWindow(harness, model)
	return capForDelivery(batchBudgetForWindow(window, known), runner), window, known
}

// singleCallBudget is the inline byte budget for the payloads of one model
// call that cannot be split (layering, describe): the same record budget
// review batching packs to for this harness and model.
func singleCallBudget(runner AgentRunner) int {
	budget, _, _ := reviewBatchBudget(runner)
	return budget
}

// checkPromptBudget refuses a rendered prompt past the context budget: the
// payload budget plus the template overhead. Every model step renders
// through runBatches, so this one check guards all of them.
func checkPromptBudget(runner AgentRunner, prompt string) error {
	limit := singleCallBudget(runner) + promptOverheadBytes
	if len(prompt) > limit {
		return fmt.Errorf("rendered prompt is %d KiB, over the %d KiB context budget", len(prompt)>>10, limit>>10)
	}
	return nil
}

// runnerIdentity names the harness and model a runner will invoke, the key
// its context window is remembered under. Runners that are not harness
// configs (test fakes) have no identity.
func runnerIdentity(runner AgentRunner) (harness, model string) {
	switch cfg := innerRunner(runner).(type) {
	case RunnerConfig:
		return harnessName(cfg.Bin), cfg.Model
	case *RunnerConfig:
		if cfg != nil {
			return harnessName(cfg.Bin), cfg.Model
		}
	}
	return "", ""
}

// batchBudgetLine reports the record budget a review pass batches under and
// the context window it came from, for the progress line.
func batchBudgetLine(pass PassName, budget, window int, known bool) string {
	source := "default, context window not reported yet"
	if known {
		source = fmt.Sprintf("context window %d tokens", window)
	}
	return fmt.Sprintf("%s batching: up to %d KiB of records per call (%s)", pass, budget>>10, source)
}

// harnessName is the harness a binary runs: its capability name, or the
// binary's base name when no capability set matches.
func harnessName(bin string) string {
	if caps, err := harnessCaps(bin); err == nil {
		return caps.Name
	}
	return filepath.Base(bin)
}
