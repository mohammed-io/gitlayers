package changestack

import (
	"path"
	"strings"
)

// Test-line classification mirrors the existing `test_file` marker used by
// the layering manifest: a test file's hunks are all test hunks, and inside
// a non-test file a hunk counts as test only when every changed line sits
// inside a recognized test scope. Mixed or ambiguous hunks stay product
// code so the split is conservative.

type testTextLine struct {
	text    string
	changed bool
}

// testDirNames are directory segments that mark test placement (same set as
// the layering manifest's test_file marker).
var testDirNames = map[string]bool{
	"test": true, "tests": true, "testing": true, "e2e": true,
	"spec": true, "__tests__": true, "__test__": true,
}

// isTestFilePath reports whether a path is a test file by the manifest's
// anchored naming rules: test suffix, test directory, or test prefix.
func isTestFilePath(p string) bool {
	base := strings.ToLower(path.Base(p))
	segments := strings.Split(strings.ToLower(p), "/")

	for _, seg := range segments {
		if seg == "__tests__" || seg == "testdata" || testDirNames[seg] {
			return true
		}
	}
	switch {
	case strings.HasSuffix(base, "_test.go"),
		strings.HasSuffix(base, "_test.ts"),
		strings.HasSuffix(base, ".test.js"),
		strings.HasSuffix(base, ".test.tsx"),
		strings.HasSuffix(base, ".spec.ts"),
		strings.HasSuffix(base, "_test.py"),
		strings.HasSuffix(base, ".snap"):
		return true
	}
	for _, suf := range []string{".test.", ".spec.", "_test.", "-test.", ".e2e."} {
		if strings.Contains(base, suf) {
			return true
		}
	}
	if strings.HasSuffix(base, ".test") || strings.HasSuffix(base, ".spec") {
		return true
	}
	for _, pre := range []string{"test_", "spec_"} {
		if strings.HasPrefix(base, pre) {
			return true
		}
	}
	return false
}

// hunkIsTest applies the test_file marker semantics to one parsed hunk.
func hunkIsTest(filePath string, h parsedHunk) bool {
	if isTestFilePath(filePath) {
		return true
	}
	return hunkIsEntirelyTest(h.header, h.rows)
}

// hunkIsEntirelyTest reports whether a hunk in a non-test file is wholly
// test code. Without a recognized test marker the hunk is product code.
func hunkIsEntirelyTest(header string, rows []parsedRow) bool {
	lines := make([]testTextLine, len(rows))
	for i, row := range rows {
		lines[i] = testTextLine{
			text:    row.text,
			changed: row.kind == "add" || row.kind == "del",
		}
	}
	headerMarker := isTestMarkerLine(hunkHeaderSection(header))
	marks := markTestScopes(lines, headerMarker)
	changed := 0
	for i, line := range lines {
		if !line.changed || strings.TrimSpace(line.text) == "" {
			continue
		}
		changed++
		if !marks[i] {
			return false
		}
	}
	return changed > 0
}

// hunkHeaderSection returns the function/context section after the second
// "@@" of a unified hunk header.
func hunkHeaderSection(header string) string {
	parts := strings.SplitN(header, "@@", 3)
	if len(parts) < 3 {
		return ""
	}
	return strings.TrimSpace(parts[2])
}

// markTestScopes marks line indexes covered by a recognized test scope.
// It handles brace-delimited blocks (Go/JS/TS/Java/Rust/C#), attribute
// lines decorating the following declaration, and indentation blocks
// (Python-style trailing colon).
func markTestScopes(lines []testTextLine, headerMarker bool) []bool {
	marks := make([]bool, len(lines))
	if len(lines) == 0 {
		return marks
	}
	if headerMarker {
		hasBrace := false
		for _, line := range lines {
			if braceDelta(line.text) != 0 {
				hasBrace = true
				break
			}
		}
		if !hasBrace {
			for i := range marks {
				marks[i] = true
			}
			return marks
		}
		// The header names the enclosing test function/module; a hunk can
		// start inside it with one unclosed block at the start.
		depth := 1
		for i := 0; i < len(lines) && depth > 0; i++ {
			marks[i] = true
			depth += braceDelta(lines[i].text)
		}
	}

	// markBrace marks a brace-delimited scope starting at start whose
	// opening line's brace delta is initial; returns the first index after
	// the scope.
	markBrace := func(start, initial int) int {
		marks[start] = true
		depth := initial
		j := start + 1
		for ; j < len(lines) && depth > 0; j++ {
			marks[j] = true
			depth += braceDelta(lines[j].text)
		}
		return j
	}
	// markIndent marks an indentation scope starting at start (line ends ":").
	markIndent := func(start int) int {
		base := lineIndent(lines[start].text)
		marks[start] = true
		j := start + 1
		for ; j < len(lines); j++ {
			t := strings.TrimSpace(lines[j].text)
			if t == "" {
				marks[j] = true
				continue
			}
			if lineIndent(lines[j].text) <= base {
				break
			}
			marks[j] = true
		}
		return j
	}

	for i := 0; i < len(lines); {
		if marks[i] {
			i++
			continue
		}
		txt := strings.TrimSpace(lines[i].text)
		if !isTestMarkerLine(txt) {
			i++
			continue
		}
		marks[i] = true
		// Python-style indentation scope: a declaration line ending in ":".
		if strings.HasSuffix(txt, ":") && !strings.Contains(txt, "{") {
			i = markIndent(i)
			continue
		}
		// Brace scope opened on the marker line itself.
		if d := braceDelta(txt); d > 0 {
			i = markBrace(i, d)
			continue
		}
		// A complete one-line test body (balanced braces on the marker).
		if strings.Contains(txt, "{") && strings.Contains(txt, "}") {
			i++
			continue
		}
		// Attribute/decorator marker, or a marker that precedes the
		// declaration/block that carries the brace.
		j := i + 1
		for ; j < len(lines); j++ {
			t := strings.TrimSpace(lines[j].text)
			if t == "" {
				marks[j] = true
				continue
			}
			if isAttributeLine(t) || isTestMarkerLine(t) {
				marks[j] = true
				if strings.HasSuffix(t, ":") && !strings.Contains(t, "{") {
					i = markIndent(j)
					j = -1
					break
				}
				if d := braceDelta(t); d > 0 {
					i = markBrace(j, d)
					j = -1
					break
				}
				if strings.Contains(t, "{") && strings.Contains(t, "}") {
					i = j + 1
					j = -1
					break
				}
				continue
			}
			// First non-attribute declaration line: include it and the
			// block it opens.
			marks[j] = true
			if d := braceDelta(t); d > 0 {
				i = markBrace(j, d)
				j = -1
				break
			}
			if strings.Contains(t, "{") && strings.Contains(t, "}") {
				i = j + 1
				j = -1
				break
			}
			if strings.HasSuffix(t, ":") && !strings.Contains(t, "{") {
				i = markIndent(j)
				j = -1
				break
			}
			// Allman-style opening brace on the following line.
			k := j + 1
			for k < len(lines) && strings.TrimSpace(lines[k].text) == "" {
				marks[k] = true
				k++
			}
			if k < len(lines) {
				if d := braceDelta(lines[k].text); d > 0 {
					marks[k] = true
					i = markBrace(k, d)
					j = -1
					break
				}
			}
			i = j + 1
			j = -1
			break
		}
		if j != -1 {
			i = j
		}
	}
	return marks
}

func lineIndent(s string) int {
	n := 0
	for _, r := range s {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

// braceDelta counts braces outside string literals and line comments.
func braceDelta(s string) int {
	delta := 0
	var quote byte
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '/' {
			break
		}
		switch c {
		case '"', '\'', '`':
			quote = c
		case '{':
			delta++
		case '}':
			delta--
		}
	}
	return delta
}

func isAttributeLine(t string) bool {
	t = strings.TrimSpace(t)
	return strings.HasPrefix(t, "@") || strings.HasPrefix(t, "#[") ||
		(strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]"))
}

// isTestMarkerLine recognizes declaration/framework lines that open a test
// scope. It is intentionally anchored to leading markers so production
// identifiers containing "test" do not match.
func isTestMarkerLine(s string) bool {
	t := strings.TrimSpace(s)
	if t == "" {
		return false
	}
	for _, p := range []string{
		"#[cfg(test)]", "#[test]", "#[tokio::test", "#[async_std::test",
		"#[rstest", "#[test_case", "#[cfg_attr(test",
		"@Test", "@ParameterizedTest", "@RepeatedTest", "@TestFactory", "@Nested",
		"[Fact]", "[Theory]", "[Test]", "[TestMethod]", "[TestCase]",
		"RSpec.describe",
	} {
		if strings.HasPrefix(t, p) && markerBoundary(t, len(p)) {
			return true
		}
	}
	if strings.HasPrefix(t, "mod tests") &&
		funcMarkerBoundary(t, len("mod tests")) {
		return true
	}
	for _, p := range []string{"func Test", "func Benchmark", "func Example", "func Fuzz"} {
		if strings.HasPrefix(t, p) && funcMarkerBoundary(t, len(p)) {
			return true
		}
	}
	if strings.HasPrefix(t, "func test") && funcMarkerBoundary(t, len("func test")) {
		return true
	}
	for _, p := range []string{"def test_", "def test"} {
		if strings.HasPrefix(t, p) && funcMarkerBoundary(t, len(p)) {
			return true
		}
	}
	if strings.HasPrefix(t, "class Test") && funcMarkerBoundary(t, len("class Test")) {
		return true
	}
	for _, p := range []string{
		"describe(", "describe.", "describe ", "it(", "it.", "it ", "xit(", "xdescribe(",
		"fit(", "fdescribe(", "test(", "test.", "test ", "test \"", "test '",
		"beforeEach(", "afterEach(", "beforeAll(", "afterAll(", "context(", "specify(",
	} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// markerBoundary rejects a lowercase/digit continuation so "Testing" is not
// read as a "Test" marker; uppercase test suffixes (TestFoo) are accepted.
func markerBoundary(s string, n int) bool {
	if n >= len(s) {
		return true
	}
	c := s[n]
	return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9')
}

// funcMarkerBoundary allows an uppercase suffix (TestFoo) but rejects a
// lowercase continuation (Testing).
func funcMarkerBoundary(s string, n int) bool {
	if n >= len(s) {
		return true
	}
	c := s[n]
	return !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9')
}
