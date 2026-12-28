package main

import (
	"testing"

	"github.com/mohammed-io/letsreview/internal/config"
	"github.com/mohammed-io/letsreview/internal/layergen"
)

func TestDependencyCheckNeedsTheSecurityReview(t *testing.T) {
	off := false
	cases := []struct {
		name     string
		harness  config.Harness
		depsRuns bool
	}{
		{"both on", config.Harness{}, true},
		{"security off", config.Harness{Security: config.Pass{Enabled: &off}}, false},
		{"only the check off", config.Harness{Deps: config.Pass{Enabled: &off}}, false},
	}
	for _, c := range cases {
		if got := !disabledPasses(c.harness)[layergen.PassDeps]; got != c.depsRuns {
			t.Errorf("%s: dependency check runs = %v, want %v", c.name, got, c.depsRuns)
		}
	}
}
