package layergen

import (
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// The deps step reads the lockfile sections of the snapshot diff and reports
// concrete signals only. It is deterministic: no model, no network, and no
// file outside the diff, so a retry reads the same bytes as the run did.
//
// It works hunk by hunk. A package is compared with itself only when both
// sides of the change are visible in one hunk, so a signal is never guessed
// from lines the diff does not show. Lockfiles it does not parse (pnpm, bun,
// Gemfile, poetry, ...) are skipped without a finding.

// depFinding is one reported signal, before it becomes a review finding.
type depFinding struct {
	Path     string
	Line     int
	Severity string
	Title    string
	Detail   string
	Question string
}

// depsFormat describes one lockfile dialect for the entry engine.
type depsFormat struct {
	// entry reports whether a line (without its diff prefix) opens a package
	// entry. The key is the header's when it carries one, else the name field.
	entry func(text string) (key string, ok bool)
	// field reports a field line of an entry: its name and value.
	field func(text string) (name, value string, ok bool)
	// defaultSource reports whether a resolved URL or source is the
	// ecosystem's public registry.
	defaultSource func(value string) bool
	// sourceField and integrityField name the fields holding the package's
	// source URL and its checksum in this dialect.
	sourceField, integrityField string
}

var (
	hunkHeaderRe = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@`)
	npmEntryRe   = regexp.MustCompile(`^    "([^"]+)": \{$`)
	npmFieldRe   = regexp.MustCompile(`^      "(version|resolved|integrity|hasInstallScript)": (.+?),?$`)
	yarnEntryRe  = regexp.MustCompile(`^"?([^\s#"][^:]*?)"?:$`)
	yarnFieldRe  = regexp.MustCompile(`^  (version|resolved|integrity) "?(.+?)"?$`)
	cargoFieldRe = regexp.MustCompile(`^(name|version|source|checksum) = "(.*)"$`)
	goSumRe      = regexp.MustCompile(`^(\S+) (v\S+?)(/go\.mod)? (h1:\S+)$`)
)

var npmFormat = depsFormat{
	entry: func(text string) (string, bool) {
		m := npmEntryRe.FindStringSubmatch(text)
		if m == nil {
			return "", false
		}
		return m[1], true
	},
	field: func(text string) (string, string, bool) {
		m := npmFieldRe.FindStringSubmatch(text)
		if m == nil {
			return "", "", false
		}
		return m[1], strings.Trim(m[2], `"`), true
	},
	defaultSource: func(value string) bool {
		return hostOf(value) == "registry.npmjs.org"
	},
	sourceField: "resolved", integrityField: "integrity",
}

var yarnFormat = depsFormat{
	entry: func(text string) (string, bool) {
		m := yarnEntryRe.FindStringSubmatch(text)
		if m == nil {
			return "", false
		}
		// The first spec names the package: "name@range" or "@scope/name@range".
		spec := strings.Trim(strings.TrimSpace(strings.Split(m[1], ",")[0]), `"`)
		if i := strings.LastIndex(spec, "@"); i > 0 {
			return spec[:i], true
		}
		return spec, true
	},
	field: func(text string) (string, string, bool) {
		m := yarnFieldRe.FindStringSubmatch(text)
		if m == nil {
			return "", "", false
		}
		return m[1], m[2], true
	},
	defaultSource: func(value string) bool {
		host := hostOf(value)
		return host == "registry.yarnpkg.com" || host == "registry.npmjs.org"
	},
	sourceField: "resolved", integrityField: "integrity",
}

const cratesIndexSource = "registry+https://github.com/rust-lang/crates.io-index"

var cargoFormat = depsFormat{
	entry: func(text string) (string, bool) {
		return "", text == "[[package]]"
	},
	field: func(text string) (string, string, bool) {
		m := cargoFieldRe.FindStringSubmatch(text)
		if m == nil {
			return "", "", false
		}
		return m[1], m[2], true
	},
	defaultSource: func(value string) bool { return value == cratesIndexSource },
	sourceField:   "source", integrityField: "checksum",
}

// hostOf returns the host of a URL-shaped value, or "" when it has none.
func hostOf(value string) string {
	u, err := url.Parse(value)
	if err != nil {
		return ""
	}
	return u.Host
}

// sourceKey identifies where a package comes from: the source kind ("git",
// "registry", or the URL scheme) and the host. Two sources with one key are
// the same place to a reviewer, so a change between them is what gets
// reported.
func sourceKey(value string) string {
	scheme := value
	if i := strings.Index(value, "://"); i >= 0 {
		scheme = value[:i]
	}
	kind := scheme
	if i := strings.Index(scheme, "+"); i >= 0 {
		kind = scheme[:i]
	}
	return kind + "|" + hostOf(value)
}

// depsEntry is one package as one side of a hunk shows it.
type depsEntry struct {
	key      string
	header   int  // new-side line of the header; 0 on the old side
	added    bool // the header line is an added line
	fields   map[string]string
	lines    map[string]int  // new-side line of each field
	have     map[string]bool // field visible on this side
	addedFld map[string]bool // field shown as an added line
	removed  map[string]bool // field shown as a removed line
}

func newDepsEntry(key string, header int, added bool) *depsEntry {
	return &depsEntry{
		key: key, header: header, added: added,
		fields: map[string]string{}, lines: map[string]int{}, have: map[string]bool{},
		addedFld: map[string]bool{}, removed: map[string]bool{},
	}
}

// name is the entry's package name: its header key, or its name field.
func (e *depsEntry) name() string {
	if e.key != "" {
		return e.key
	}
	return e.fields["name"]
}

// depsSide collects the entries one side of a hunk shows. Every line fed to
// a side is that side's content: the old side takes removed and context
// lines, the new side takes added and context lines.
type depsSide struct {
	entries []*depsEntry
	cur     *depsEntry
}

func (s *depsSide) feed(f depsFormat, text string, shown byte, lineNo int) {
	if key, ok := f.entry(text); ok {
		s.cur = newDepsEntry(key, lineNo, shown == '+')
		s.entries = append(s.entries, s.cur)
		return
	}
	if s.cur == nil {
		return
	}
	name, value, ok := f.field(text)
	if !ok {
		return
	}
	s.cur.fields[name] = value
	s.cur.lines[name] = lineNo
	s.cur.have[name] = true
	switch shown {
	case '+':
		s.cur.addedFld[name] = true
	case '-':
		s.cur.removed[name] = true
	}
}

// depsHunk is one hunk and its first new-side line.
type depsHunk struct {
	start int
	lines []string
}

// splitDepsHunks cuts one file section into hunks.
func splitDepsHunks(section string) []depsHunk {
	var hunks []depsHunk
	for _, line := range strings.Split(section, "\n") {
		if m := hunkHeaderRe.FindStringSubmatch(line); m != nil {
			start, _ := strconv.Atoi(m[1])
			hunks = append(hunks, depsHunk{start: start})
			continue
		}
		if len(hunks) == 0 || line == "" {
			continue
		}
		hunks[len(hunks)-1].lines = append(hunks[len(hunks)-1].lines, line)
	}
	return hunks
}

// analyzeEntryFormat runs the entry engine over every hunk of one section.
func analyzeEntryFormat(filePath, section string, f depsFormat) []depFinding {
	var out []depFinding
	for _, h := range splitDepsHunks(section) {
		var oldS, newS depsSide
		newNo := h.start
		for _, line := range h.lines {
			shown, text := line[0], line[1:]
			switch shown {
			case '+':
				newS.feed(f, text, '+', newNo)
				newNo++
			case '-':
				oldS.feed(f, text, '-', 0)
			case ' ':
				oldS.feed(f, text, ' ', 0)
				newS.feed(f, text, ' ', newNo)
				newNo++
			}
		}
		out = append(out, compareEntries(filePath, oldS, newS, f)...)
	}
	return out
}

// compareEntries pairs each new-side entry with its old-side counterpart in
// the same hunk and applies the rules to it.
func compareEntries(filePath string, oldS, newS depsSide, f depsFormat) []depFinding {
	oldByName := map[string]*depsEntry{}
	for _, e := range oldS.entries {
		if _, dup := oldByName[e.name()]; !dup {
			oldByName[e.name()] = e
		}
	}
	var out []depFinding
	for _, e := range newS.entries {
		if e.name() == "" {
			continue
		}
		out = append(out, entrySignals(filePath, e, oldByName[e.name()], f)...)
	}
	return out
}

// entrySignals applies the deps rules to one package. Every rule reports a
// field that this change added, so unchanged packages never produce findings.
// old is nil when no old-side entry is visible in the hunk.
func entrySignals(filePath string, e, old *depsEntry, f depsFormat) []depFinding {
	var out []depFinding
	pkg := e.name()
	oldVersion := ""
	oldVersionKnown := old != nil && old.have["version"]
	if oldVersionKnown {
		oldVersion = old.fields["version"]
	}
	sameVersion := oldVersionKnown && e.have["version"] && e.fields["version"] == oldVersion

	src := e.fields[f.sourceField]
	if e.addedFld[f.sourceField] {
		if strings.HasPrefix(src, "http://") {
			out = append(out, depFinding{
				Path: filePath, Line: e.lines[f.sourceField], Severity: "major",
				Title:  "Dependency fetched over plain HTTP: " + pkg,
				Detail: "The lockfile now resolves " + pkg + " from " + src + ". Plain HTTP can be tampered with in transit; use HTTPS.",
			})
		} else if !f.defaultSource(src) {
			// A private registry the old side already used is fine: only a
			// host the change introduces is reported, and only when the old
			// side is visible enough to know what it used.
			oldSrc, oldKnown := "", false
			if old != nil && old.have[f.sourceField] {
				oldSrc, oldKnown = old.fields[f.sourceField], true
			} else if old == nil && e.added {
				oldKnown = true
			}
			if oldKnown && sourceKey(oldSrc) != sourceKey(src) {
				out = append(out, depFinding{
					Path: filePath, Line: e.lines[f.sourceField], Severity: "minor",
					Title:    "Dependency now resolves from a non-default source: " + pkg,
					Detail:   "The lockfile resolves " + pkg + " from " + src + ", not the ecosystem's public registry.",
					Question: "Is " + src + " an approved source for " + pkg + "?",
				})
			}
		}
	}

	if sameVersion && old.have[f.integrityField] {
		field := f.integrityField
		oldInt, newInt := old.fields[field], e.fields[field]
		removed := !e.have[field] && old.removed[field]
		changed := e.have[field] && oldInt != newInt
		if oldInt != "" && (changed || removed) {
			out = append(out, depFinding{
				Path: filePath, Line: lineOr(e.lines[field], e.header), Severity: "major",
				Title:  "Checksum changed for an unchanged version: " + pkg,
				Detail: "The integrity hash of " + pkg + " " + e.fields["version"] + " changed while its version stayed the same. Re-resolve the package and confirm the new hash against the publisher before merging.",
			})
		}
	}

	if e.addedFld["hasInstallScript"] && e.fields["hasInstallScript"] == "true" &&
		(old == nil && e.added || old != nil && old.fields["hasInstallScript"] != "true") {
		out = append(out, depFinding{
			Path: filePath, Line: e.lines["hasInstallScript"], Severity: "major",
			Title:    "Install script added: " + pkg,
			Detail:   pkg + " now runs an install script when it is installed.",
			Question: "Should " + pkg + " be allowed to run an install script?",
		})
	}

	if oldVersionKnown && e.addedFld["version"] && majorOf(e.fields["version"]) < majorOf(oldVersion) {
		out = append(out, depFinding{
			Path: filePath, Line: e.lines["version"], Severity: "major",
			Title:  "Major version downgrade: " + pkg,
			Detail: pkg + " moves from " + oldVersion + " to " + e.fields["version"] + ", a lower major version.",
		})
	}
	return out
}

func lineOr(line, fallback int) int {
	if line != 0 {
		return line
	}
	return fallback
}

// majorOf parses the leading number of a version ("v2.1.0", "2.1.0", "^2"),
// or -1 when there is none.
func majorOf(version string) int {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	head := v
	if i := strings.IndexAny(v, ".-+"); i >= 0 {
		head = v[:i]
	}
	n, err := strconv.Atoi(head)
	if err != nil {
		return -1
	}
	return n
}

// goSumLine is one go.sum line as the analysis reads it.
type goSumLine struct {
	module, version, hash string
	goMod                 bool
	line                  int
}

// analyzeGoSum compares go.sum lines within each hunk: a module version whose
// hash changed, and a module that moved to a lower major version.
func analyzeGoSum(filePath, section string) []depFinding {
	var out []depFinding
	for _, h := range splitDepsHunks(section) {
		var removed, added []goSumLine
		newNo := h.start
		for _, line := range h.lines {
			shown, text := line[0], line[1:]
			m := goSumRe.FindStringSubmatch(text)
			switch shown {
			case '-':
				if m != nil {
					removed = append(removed, goSumLine{module: m[1], version: m[2], hash: m[4], goMod: m[3] != ""})
				}
			case '+':
				if m != nil {
					added = append(added, goSumLine{module: m[1], version: m[2], hash: m[4], goMod: m[3] != "", line: newNo})
				}
				newNo++
			case ' ':
				newNo++
			}
		}
		for _, n := range added {
			if n.goMod {
				continue
			}
			for _, o := range removed {
				if o.goMod || o.module != n.module {
					continue
				}
				if o.version == n.version && o.hash != n.hash {
					out = append(out, depFinding{
						Path: filePath, Line: n.line, Severity: "major",
						Title:  "Checksum changed for an unchanged version: " + n.module,
						Detail: "The go.sum hash of " + n.module + " " + n.version + " changed while the version stayed the same. Confirm the new hash against the module proxy before merging.",
					})
				}
				if majorOf(n.version) < majorOf(o.version) {
					out = append(out, depFinding{
						Path: filePath, Line: n.line, Severity: "major",
						Title:  "Major version downgrade: " + n.module,
						Detail: n.module + " moves from " + o.version + " to " + n.version + ", a lower major version.",
					})
				}
			}
		}
	}
	return out
}

// lockAnalyzers maps a lockfile base name to its analysis.
var lockAnalyzers = map[string]func(filePath, section string) []depFinding{
	"package-lock.json":   func(p, s string) []depFinding { return analyzeEntryFormat(p, s, npmFormat) },
	"npm-shrinkwrap.json": func(p, s string) []depFinding { return analyzeEntryFormat(p, s, npmFormat) },
	"yarn.lock":           func(p, s string) []depFinding { return analyzeEntryFormat(p, s, yarnFormat) },
	"Cargo.lock":          func(p, s string) []depFinding { return analyzeEntryFormat(p, s, cargoFormat) },
	"go.sum":              analyzeGoSum,
}

// analyzeDeps reads the lockfile sections of a diff and returns every signal,
// in diff order. Lockfiles without an analyzer are skipped.
func analyzeDeps(lockSections string) []depFinding {
	var out []depFinding
	for _, sec := range splitSections([]byte(lockSections)) {
		filePath := sectionPath(sec)
		analyze, ok := lockAnalyzers[path.Base(filePath)]
		if !ok {
			continue
		}
		out = append(out, analyze(filePath, string(sec))...)
	}
	return out
}
