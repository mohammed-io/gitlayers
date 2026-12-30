package main

import (
	"slices"
	"strings"
	"testing"
)

func TestShutdownStepsReplayToALateWatcher(t *testing.T) {
	steps := &shutdownSteps{}
	steps.add("one")

	var seen [][]string
	steps.watch(func(sofar []string) { seen = append(seen, sofar) })
	steps.add("two")

	want := [][]string{{"one"}, {"one", "two"}}
	if !slices.EqualFunc(seen, want, slices.Equal) {
		t.Fatalf("watcher saw %q, want %q", seen, want)
	}
}

func TestShutdownScreenCarriesStepsAsData(t *testing.T) {
	script := shutdownScreenScript([]string{`</script>"; alert(1)`})
	if !strings.HasSuffix(script, `)(["\u003c/script\u003e\"; alert(1)"]);`) {
		t.Fatalf("steps must be passed as an encoded list, got tail %q", script[len(script)-60:])
	}
}
