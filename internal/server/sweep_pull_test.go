package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSweepKeepsPullSnapshots(t *testing.T) {
	workspace := t.TempDir()
	path := pullManifestPath(workspace)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if shouldSweep(context.Background(), workspace, "HEAD", true) {
		t.Error("a stored pull request snapshot must survive the sweep")
	}
	if !shouldSweep(context.Background(), filepath.Join(workspace, "gone"), "HEAD", false) {
		t.Error("a deleted directory is still swept")
	}
}
