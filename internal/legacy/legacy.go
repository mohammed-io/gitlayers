// Package legacy keeps data saved under the tool's former name, letsreview,
// readable after the rename to gitlayers. Nothing is moved or copied: an old
// location stays in use until a new one exists.
package legacy

import (
	"os"
	"path/filepath"
	"strings"
)

// Path returns parent/name, or parent/oldName when only the old one exists.
func Path(parent, name, oldName string) string {
	current := filepath.Join(parent, name)
	if exists(current) {
		return current
	}
	if old := filepath.Join(parent, oldName); exists(old) {
		return old
	}
	return current
}

// Dir is Path for a plain data directory named after the tool.
func Dir(parent string) string { return Path(parent, "gitlayers", "letsreview") }

// DotDir is Path for the hidden directory in a home directory or repository.
func DotDir(parent string) string { return Path(parent, ".gitlayers", ".letsreview") }

// Database returns the default database under a home directory.
func Database(home string) string {
	// Look for the files themselves: an empty new directory must not hide the
	// old database.
	current := filepath.Join(home, ".gitlayers", "gitlayers-v2.db")
	old := filepath.Join(home, ".letsreview", "letsreview-v2.db")
	if !exists(current) && exists(old) {
		return old
	}
	return filepath.Join(DotDir(home), "gitlayers-v2.db")
}

// Env copies each LETSREVIEW_* variable to its GITLAYERS_* name unless the new
// one is already set.
func Env() {
	for _, entry := range os.Environ() {
		key, value, _ := strings.Cut(entry, "=")
		rest, ok := strings.CutPrefix(key, "LETSREVIEW_")
		if !ok {
			continue
		}
		if _, set := os.LookupEnv("GITLAYERS_" + rest); !set {
			os.Setenv("GITLAYERS_"+rest, value)
		}
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
