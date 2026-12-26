package layergen

import (
	"bytes"
	"path"
	"path/filepath"
)

// lockFileNames are dependency lockfiles, matched on their base name. Their
// content is machine-generated pins, so the model passes never receive it:
// it is excluded from every staged diff, batch record, describe sketch and
// file-index entry. The files stay in the manifest, the layering file list
// and the diff UI; the deps step reviews the ones it understands.
var lockFileNames = map[string]bool{
	"package-lock.json":   true,
	"npm-shrinkwrap.json": true,
	"yarn.lock":           true,
	"pnpm-lock.yaml":      true,
	"bun.lock":            true,
	"bun.lockb":           true,
	"deno.lock":           true,
	"go.sum":              true,
	"Cargo.lock":          true,
	"Gemfile.lock":        true,
	"composer.lock":       true,
	"poetry.lock":         true,
	"Pipfile.lock":        true,
	"uv.lock":             true,
	"pdm.lock":            true,
	"Podfile.lock":        true,
	"Package.resolved":    true,
	"pubspec.lock":        true,
	"mix.lock":            true,
	"flake.lock":          true,
	"packages.lock.json":  true,
	"gradle.lockfile":     true,
	".terraform.lock.hcl": true,
	"conan.lock":          true,
}

// isLockFile reports whether a repository path names a dependency lockfile.
func isLockFile(p string) bool {
	return lockFileNames[path.Base(filepath.ToSlash(p))]
}

// withoutLockSections returns the unified diff with every lockfile section
// removed. Other sections keep their bytes and order.
func withoutLockSections(raw string) string {
	var out bytes.Buffer
	for _, sec := range splitSections([]byte(raw)) {
		if !isLockFile(sectionPath(sec)) {
			out.Write(sec)
		}
	}
	return out.String()
}

// lockSectionsOnly returns just the lockfile sections of the unified diff, in
// order. The deps step reads these; nothing else does.
func lockSectionsOnly(raw string) string {
	var out bytes.Buffer
	for _, sec := range splitSections([]byte(raw)) {
		if isLockFile(sectionPath(sec)) {
			out.Write(sec)
		}
	}
	return out.String()
}

// reviewableFileCount counts the files a model pass can be asked about: every
// manifest file except lockfiles, which no model pass sees.
func reviewableFileCount(files []ContextFile) int {
	n := 0
	for _, f := range files {
		if !isLockFile(f.Path) {
			n++
		}
	}
	return n
}
