package layergen

import (
	"encoding/json"
	"fmt"
	"strings"
)

// The layering prompt must fit the model's context, but the full file index
// carries every file's diff. When it is oversized, the index degrades in
// steps instead of failing, and every step still lists every changed file so
// the grouping is complete without reading the whole index:
//
//  1. full index (today's behavior): inline when it fits the budget,
//     otherwise staged as a readable file on StagedFileReads harnesses;
//  2. abridged list: one object per file (id, path, status, counts, hunk
//     ranges), inline, with a note naming where the full entries live;
//  3. directory-grouped list: files grouped under their directory at the
//     deepest depth that fits, collapsing toward the repository root.
//
// Hunk ranges are not in the output schema (layering answers file ids only),
// so they are kept only as grouping context in steps 2 and 3.

// layeringIndexName is the staged full index's filename under inputs/.
const layeringIndexName = "layering-index.json"

// compactEntry is one file in the abridged list. Hunks encode as "start-end",
// with a trailing "t" for a hunk whose test_file is true.
type compactEntry struct {
	ID      string   `json:"id"`
	Path    string   `json:"path"`
	Status  string   `json:"status"`
	Added   int      `json:"added"`
	Deleted int      `json:"deleted"`
	Hunks   []string `json:"hunks"`
}

// dirGroup lists the files under one directory. Each file line is
// "<id> <name> <status> +<added> -<deleted>".
type dirGroup struct {
	Dir   string   `json:"dir"`
	Files []string `json:"files"`
}

// compactHunks encodes one file's hunks for the abridged list.
func compactHunks(mf ManifestFile) []string {
	out := make([]string, 0, len(mf.Hunks))
	for _, h := range mf.Hunks {
		s := fmt.Sprintf("%d-%d", h.Range[0], h.Range[1])
		if h.TestFile {
			s += "t"
		}
		out = append(out, s)
	}
	return out
}

// abridgeNote explains an abridged index to the model. fullRef is the staged
// full index the model may read selectively, or "" when none is readable.
func abridgeNote(fullRef string, grouped bool) string {
	var b strings.Builder
	b.WriteString("Abridged to fit the context budget. Every changed file is listed; diffs are omitted. ")
	if grouped {
		b.WriteString(`Files are grouped under "dirs"; each file line is "<id> <name> <status> +<added> -<deleted>". `)
	} else {
		b.WriteString(`Each file lists its hunks as "start-end" line ranges; a trailing "t" marks a test-only hunk. `)
	}
	if fullRef != "" {
		// The reference closes the note with no trailing punctuation: a
		// reader that scans for @paths must not capture a sentence period.
		fmt.Fprintf(&b, "Read the full index selectively with the file tools, one entry per line, only where a file's content decides its layer. Full index: %s", fullRef)
	} else {
		b.WriteString("This run cannot read the full index, so group from the listed paths, statuses, counts, and hunk ranges.")
	}
	return b.String()
}

// abridgedFiles renders step 2: every file as one compact object, one per
// line inside the "files" array.
func abridgedFiles(note string, files []ManifestFile) []byte {
	entries := make([]any, 0, len(files))
	for _, mf := range files {
		entries = append(entries, compactEntry{
			ID: mf.ID, Path: mf.Path, Status: mf.Status,
			Added: mf.Added, Deleted: mf.Deleted, Hunks: compactHunks(mf),
		})
	}
	return renderAbridged(note, "files", entries)
}

// dirGroupsAt groups files by their first depth directory segments, keeping
// the order of first appearance. Files at the root group under ".".
func dirGroupsAt(files []ManifestFile, depth int) []dirGroup {
	var order []string
	byDir := map[string]*dirGroup{}
	for _, mf := range files {
		segs := strings.Split(mf.Path, "/")
		dirSegs := segs[:len(segs)-1]
		if depth < len(dirSegs) {
			dirSegs = dirSegs[:depth]
		}
		dir := strings.Join(dirSegs, "/")
		if dir == "" {
			dir = "."
		}
		g, ok := byDir[dir]
		if !ok {
			g = &dirGroup{Dir: dir}
			byDir[dir] = g
			order = append(order, dir)
		}
		g.Files = append(g.Files, fmt.Sprintf("%s %s %s +%d -%d",
			mf.ID, segs[len(segs)-1], mf.Status, mf.Added, mf.Deleted))
	}
	out := make([]dirGroup, 0, len(order))
	for _, dir := range order {
		out = append(out, *byDir[dir])
	}
	return out
}

// maxDirDepth is the deepest directory nesting among the files.
func maxDirDepth(files []ManifestFile) int {
	deepest := 0
	for _, mf := range files {
		if d := strings.Count(mf.Path, "/"); d > deepest {
			deepest = d
		}
	}
	return deepest
}

// abridgedDirs renders step 3 at one grouping depth.
func abridgedDirs(note string, files []ManifestFile, depth int) []byte {
	groups := dirGroupsAt(files, depth)
	dirs := make([]any, 0, len(groups))
	for _, g := range groups {
		dirs = append(dirs, g)
	}
	return renderAbridged(note, "dirs", dirs)
}

// renderAbridged writes the stand-in {"note":...,"<key>":[...]} with one
// entry per line, so a model reading the inline index sees whole entries.
// note is the abridged index's explanation for the model; the note sits in
// the object so the inline index is self-describing.
func renderAbridged(note, key string, entries []any) []byte {
	head, _ := json.Marshal(note)
	var b strings.Builder
	fmt.Fprintf(&b, "{\"note\":%s,%q:[\n", head, key)
	writeEntries(&b, entries)
	b.WriteString("\n]}")
	return []byte(b.String())
}

func writeEntries(b *strings.Builder, entries []any) {
	for i, e := range entries {
		raw, _ := json.Marshal(e)
		b.Write(raw)
		if i < len(entries)-1 {
			b.WriteString(",\n")
		}
	}
}

// layeringIndexPayload returns the value that fills the layering prompt's
// index slot, the @inputs reference to grant for reads ("" when none), and
// the error when even the directory-grouped list exceeds the budget. Every
// returned representation lists every changed file.
func (p *Pipeline) layeringIndexPayload(runner AgentRunner, st stagedRun, files []ManifestFile, budget int) (inline, readRef string, err error) {
	full := fileIndexJSON(files)
	if len(full) <= budget {
		val, err := p.promptPayload(PassLayers, runner, st, layeringIndexName, full)
		// Only a staged @inputs reference grants a read; inline content never does.
		if !strings.HasPrefix(val, "@") {
			return val, "", err
		}
		return val, val, err
	}
	fullRef := ""
	if canReadStagedFiles(runner) {
		ref, err := stagePromptPayload(st, layeringIndexName, full)
		if err != nil {
			return "", "", err
		}
		p.notePromptPayload(PassLayers, layeringIndexName, full)
		fullRef, readRef = ref, ref
	}
	p.opts.progress(fmt.Sprintf("layering: file index is %d KiB, over the %d KiB budget; abridging", len(full)>>10, budget>>10))
	if out := abridgedFiles(abridgeNote(fullRef, false), files); len(out) <= budget {
		return string(out), readRef, nil
	}
	for depth := maxDirDepth(files); depth >= 0; depth-- {
		if out := abridgedDirs(abridgeNote(fullRef, true), files, depth); len(out) <= budget {
			return string(out), readRef, nil
		}
	}
	return "", "", fmt.Errorf("layering: %d changed files exceed the %d KiB context budget even grouped by directory", len(files), budget>>10)
}
