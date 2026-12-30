package server

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mohammed-io/letsreview/internal/changestack"
)

// maxSourceBytes bounds one file read to check a layer's screen labels.
const maxSourceBytes = 512 << 10

// verifyScreens points each literal label of the layer's screens at the line
// that holds it, and marks the ones no file of the layer holds. Placeholders
// name computed content, so are skipped.
func verifyScreens(repo string, layer changestack.Layer) {
	if layer.Screens == nil || isPullWorkspace(repo) {
		return
	}
	contents := map[string]string{}
	for _, f := range layer.Files {
		if content, err := readInside(repo, f.Path); err == nil {
			contents[f.Path] = string(content)
		}
	}
	for _, screen := range layer.Screens.Screens {
		for _, row := range screen.Rows {
			for i := range row {
				item := &row[i]
				// A block's label describes its content; it is not words on screen.
				if item.Placeholder || item.Kind == "block" || item.Label == "" {
					continue
				}
				item.Unverified = true
				for _, f := range layer.Files {
					if at := strings.Index(contents[f.Path], item.Label); at >= 0 {
						item.File, item.Line, item.Unverified = f.Path, 1+strings.Count(contents[f.Path][:at], "\n"), false
						break
					}
				}
			}
		}
	}
}

// readInside reads a file of the repository at root. os.Root refuses paths and
// symlinks that leave it.
func readInside(root, name string) ([]byte, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	file, err := dir.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxSourceBytes+1))
	if err == nil && len(content) > maxSourceBytes {
		err = errors.New("file is too large")
	}
	return content, err
}
