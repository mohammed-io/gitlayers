package layergen

import (
	"os"
	"path/filepath"
	"testing"
)

// A directory git cannot resolve (a PR snapshot workspace) must not gain a
// fake .git directory from pipeline state: the state path is empty and
// nothing is written there.
func TestPipelineStatePathNeverCreatesGitDirInPlainDirectory(t *testing.T) {
	plain := t.TempDir()
	if got := DefaultStatePath(plain); got != "" {
		t.Fatalf("plain directory state path = %q, want empty", got)
	}
	pipe := NewPipeline(Options{RepoPath: plain, OutDir: filepath.Join(t.TempDir(), "out")})
	pipe.persist()
	if _, err := os.Stat(filepath.Join(plain, ".git")); !os.IsNotExist(err) {
		t.Fatalf("pipeline state created a .git entry in a plain directory: %v", err)
	}
}
