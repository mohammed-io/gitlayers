package gitdiff

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/mohammed-io/gitlayers/internal/proc"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Mode string

const (
	ModeWorking Mode = "working"
	ModeStaged  Mode = "staged"
	ModeRefs    Mode = "refs"
)

type Request struct {
	RepoPath     string `json:"repoPath"`
	Mode         Mode   `json:"mode"`
	BaseRef      string `json:"baseRef"`
	HeadRef      string `json:"headRef"`
	ContextLines int    `json:"contextLines,omitempty"`
}

type File struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath,omitempty"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	// Raw is this file's unified diff section verbatim, starting at its
	// "diff --git" header. Never serialized in API payloads (json:"-"),
	// only consumed by index/manifest construction.
	Raw   string `json:"-"`
	Hunks []Hunk `json:"hunks"`
}

type Hunk struct {
	Header string `json:"header"`
	Lines  []Line `json:"lines"`
}

type Line struct {
	Kind      string `json:"kind"`
	OldNumber int    `json:"oldNumber,omitempty"`
	NewNumber int    `json:"newNumber,omitempty"`
	Text      string `json:"text"`
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

func Load(ctx context.Context, req Request) ([]File, error) {
	output, err := Raw(ctx, req)
	if err != nil {
		return nil, err
	}
	return ParseUnified(output), nil
}

// Raw returns the unified diff text for the request without parsing it.
// Working-tree mode also synthesizes new-file hunks for untracked files, so
// agent-written files that were never `git add`ed are still reviewable.
func Raw(ctx context.Context, req Request) (string, error) {
	repo, err := filepath.Abs(req.RepoPath)
	if err != nil {
		return "", fmt.Errorf("resolve repo path: %w", err)
	}
	if err := ensureGitRepo(ctx, repo); err != nil {
		return "", err
	}

	args, err := diffArgs(req)
	if err != nil {
		return "", err
	}

	raw, err := runGit(ctx, repo, args...)
	if err != nil {
		return "", err
	}
	if req.Mode == "" || req.Mode == ModeWorking {
		extra, err := untrackedDiff(ctx, repo)
		if err != nil {
			return raw, nil // best effort — tracked diff still works
		}
		if extra != "" {
			if raw != "" && !strings.HasSuffix(raw, "\n") {
				raw += "\n"
			}
			raw += extra
		}
	}
	return raw, nil
}

const (
	maxUntrackedFiles = 500
	maxUntrackedBytes = 1 << 20 // 1 MiB per file
)

// untrackedDiff builds "new file" diff sections for untracked, non-ignored
// files. Binary files and files over maxUntrackedBytes are skipped; the
// count is capped at maxUntrackedFiles so a stray vendored tree cannot
// flood the review.
func untrackedDiff(ctx context.Context, repo string) (string, error) {
	listing, err := runGit(ctx, repo, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return "", err
	}
	paths := strings.Split(listing, "\x00")
	sort.Strings(paths)

	var b strings.Builder
	count := 0
	for _, p := range paths {
		if p == "" {
			continue
		}
		if count >= maxUntrackedFiles {
			break
		}
		info, err := os.Lstat(filepath.Join(repo, p))
		// Lstat (not Stat): never follow symlinks out of the repo — an
		// untracked symlink pointing at ~/.ssh must not leak into the diff.
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxUntrackedBytes {
			continue
		}
		data, err := os.ReadFile(filepath.Join(repo, p))
		if err != nil || isBinary(data) {
			continue
		}
		lines := strings.Split(string(data), "\n")
		if n := len(lines); n > 0 && lines[n-1] == "" {
			lines = lines[:n-1]
		}
		if len(lines) == 0 {
			continue
		}
		fmt.Fprintf(&b, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", p, p, p, len(lines))
		for _, line := range lines {
			b.WriteString("+")
			b.WriteString(line)
			b.WriteString("\n")
		}
		count++
	}
	return b.String(), nil
}

func isBinary(data []byte) bool {
	if len(data) > 8000 {
		data = data[:8000]
	}
	return bytes.IndexByte(data, 0) >= 0
}

// Branch returns the checked-out branch name for the repository.
func Branch(ctx context.Context, repoPath string) string {
	repo, err := filepath.Abs(repoPath)
	if err != nil {
		return ""
	}
	branch, err := runGit(ctx, repo, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(branch)
}

// OriginURL returns the clone URL of the origin remote, or "".
func OriginURL(ctx context.Context, repoPath string) string {
	out, err := runGit(ctx, repoPath, "config", "--get", "remote.origin.url")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// DefaultBranch returns the branch origin's HEAD points at, or "" when the
// clone does not record it.
func DefaultBranch(ctx context.Context, repoPath string) string {
	out, err := runGit(ctx, repoPath, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(out), "origin/")
}

// HeadCommit returns the repository's current HEAD sha, or "" when git
// cannot answer (unborn HEAD, missing repo). QALAMIO-50 records it per run
// so an amended or rebased HEAD invalidates results even when the diff
// hash is unchanged.
func HeadCommit(ctx context.Context, repoPath string) string {
	repo, err := filepath.Abs(repoPath)
	if err != nil {
		return ""
	}
	sha, err := runGit(ctx, repo, "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(sha)
}

func Summary(files []File) string {
	if len(files) == 0 {
		return "No diff lines found for this comparison."
	}

	additions, deletions := 0, 0
	kinds := map[string]int{}
	names := make([]string, 0, len(files))
	for _, file := range files {
		additions += file.Additions
		deletions += file.Deletions
		kinds[file.Status]++
		names = append(names, file.Path)
	}

	return fmt.Sprintf("%d files changed with %d additions and %d deletions. Main files: %s.", len(files), additions, deletions, strings.Join(names, ", "))
}

func SelectionStats(files []File, filePath string, startLine int, endLine int) (added, removed, context int) {
	for _, line := range selectedLines(files, filePath, startLine, endLine) {
		switch line.Kind {
		case "add":
			added++
		case "del":
			removed++
		default:
			context++
		}
	}
	return
}

func ParseUnified(diff string) []File {
	lines := strings.Split(diff, "\n")
	files := []File{}
	var current *File
	var currentHunk *Hunk
	var currentRaw []string
	oldLine, newLine := 0, 0

	flushHunk := func() {
		if current != nil && currentHunk != nil {
			current.Hunks = append(current.Hunks, *currentHunk)
			currentHunk = nil
		}
	}
	flushFile := func() {
		if current != nil {
			flushHunk()
			current.Raw = strings.Join(currentRaw, "\n")
			currentRaw = nil
			files = append(files, *current)
			current = nil
		}
	}

	for i, raw := range lines {
		// The split artifact after a trailing newline is not a context
		// line: without this guard every diff grew a phantom final
		// context row on its last hunk (fabricating an extra anchor).
		if i == len(lines)-1 && raw == "" {
			continue
		}
		isFileHeader := strings.HasPrefix(raw, "diff --git ")
		if current != nil && !isFileHeader {
			currentRaw = append(currentRaw, raw)
		}
		switch {
		case isFileHeader:
			flushFile()
			current = &File{Status: "modified"}
			currentRaw = []string{raw}
			oldName, newName := splitHeaderNames(strings.TrimPrefix(raw, "diff --git "))
			current.OldPath = strings.TrimPrefix(oldName, "a/")
			current.Path = strings.TrimPrefix(newName, "b/")
		case current != nil && strings.HasPrefix(raw, "new file mode"):
			current.Status = "added"
		case current != nil && strings.HasPrefix(raw, "deleted file mode"):
			current.Status = "deleted"
		case current != nil && strings.HasPrefix(raw, "rename from "):
			current.Status = "renamed"
			current.OldPath = unquoteGitName(strings.TrimPrefix(raw, "rename from "))
		case current != nil && strings.HasPrefix(raw, "rename to "):
			current.Path = unquoteGitName(strings.TrimPrefix(raw, "rename to "))
		// A "+++ " line inside a hunk is an added line whose text starts
		// with "++ ", not a file header: only headers may set the path.
		case current != nil && currentHunk == nil && strings.HasPrefix(raw, "+++ "):
			path := unquoteGitName(strings.TrimPrefix(raw, "+++ "))
			if path != "/dev/null" {
				current.Path = strings.TrimPrefix(path, "b/")
			}
		case current != nil && strings.HasPrefix(raw, "@@ "):
			flushHunk()
			currentHunk = &Hunk{Header: raw}
			oldLine, newLine = parseHunkStart(raw)
		case current != nil && currentHunk != nil:
			if raw == `\ No newline at end of file` {
				continue
			}
			// Only ' ', '+', '-' begin hunk lines. Anything else (such as the
			// [gitlayers] budget markers in a bounded diff) is not diff text
			// and must not become a phantom context line of the last hunk.
			if raw != "" && !strings.ContainsRune(" +-", rune(raw[0])) {
				continue
			}
			line := Line{Kind: "ctx", Text: raw}
			switch {
			case strings.HasPrefix(raw, "+"):
				line.Kind = "add"
				line.NewNumber = newLine
				line.Text = strings.TrimPrefix(raw, "+")
				newLine++
				current.Additions++
			case strings.HasPrefix(raw, "-"):
				line.Kind = "del"
				line.OldNumber = oldLine
				line.Text = strings.TrimPrefix(raw, "-")
				oldLine++
				current.Deletions++
			default:
				line.OldNumber = oldLine
				line.NewNumber = newLine
				line.Text = strings.TrimPrefix(raw, " ")
				oldLine++
				newLine++
			}
			currentHunk.Lines = append(currentHunk.Lines, line)
		}
	}
	flushFile()
	return files
}

// unquoteGitName normalizes a name from a header or ---/+++ line. Git appends
// a tab to ---/+++ names containing spaces and C-quotes names with unusual
// bytes; both forms resolve to the plain path.
func unquoteGitName(s string) string {
	s = strings.TrimSuffix(s, "\t")
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	return s
}

// splitHeaderNames splits the text after "diff --git " into the a/ and b/
// names. Field splitting breaks names containing spaces, so an unquoted pair
// is split by its structure: git writes the same path twice for non-renames.
func splitHeaderNames(rest string) (string, string) {
	if strings.HasPrefix(rest, `"`) {
		if quoted, err := strconv.QuotedPrefix(rest); err == nil {
			oldName, _ := strconv.Unquote(quoted)
			return oldName, unquoteGitName(strings.TrimPrefix(rest[len(quoted):], " "))
		}
	}
	if n := (len(rest) - 5) / 2; n > 0 && len(rest) == 5+2*n && strings.HasPrefix(rest, "a/") && rest[2+n:5+n] == " b/" && rest[2:2+n] == rest[5+n:] {
		return rest[:2+n], rest[3+n:]
	}
	if i := strings.Index(rest, " b/"); i >= 0 {
		return rest[:i], rest[i+1:]
	}
	return "", ""
}

func diffArgs(req Request) ([]string, error) {
	contextArg := fmt.Sprintf("--unified=%d", normalizedContextLines(req.ContextLines))
	switch req.Mode {
	case "", ModeWorking:
		return []string{"diff", "--no-ext-diff", contextArg, "HEAD", "--"}, nil
	case ModeStaged:
		return []string{"diff", "--no-ext-diff", "--cached", contextArg, "--"}, nil
	case ModeRefs:
		if strings.TrimSpace(req.BaseRef) == "" {
			return nil, errors.New("baseRef is required for refs mode")
		}
		if strings.TrimSpace(req.HeadRef) != "" {
			return []string{"diff", "--no-ext-diff", contextArg, req.BaseRef, req.HeadRef, "--"}, nil
		}
		// Head-less: BaseRef may be a range (e.g. "main...HEAD").
		return []string{"diff", "--no-ext-diff", contextArg, req.BaseRef, "--"}, nil
	default:
		return nil, fmt.Errorf("unsupported diff mode %q", req.Mode)
	}
}

func normalizedContextLines(value int) int {
	if value <= 0 {
		return 3
	}
	if value > 200 {
		return 200
	}
	return value
}

func ensureGitRepo(ctx context.Context, repo string) error {
	output, err := runGit(ctx, repo, "rev-parse", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("%s is not a git repository: %w", repo, err)
	}
	if strings.TrimSpace(output) == "" {
		return fmt.Errorf("%s is not a git repository", repo)
	}
	return nil
}

// CheckIgnore reports which of paths match the repo's ignore rules even
// though they are already tracked (git check-ignore --no-index). Best
// effort: any git failure yields an empty set, so the "should be git
// ignored" alert layer then only carries heuristic matches.
func CheckIgnore(ctx context.Context, repo string, paths []string) map[string]bool {
	out := map[string]bool{}
	if repo == "" || len(paths) == 0 {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	// Exit 1 means "no path is ignored" — not an error for this purpose.
	res, _ := proc.Run(ctx, "git", []string{"-C", repo, "check-ignore", "--no-index", "-z", "--stdin"},
		proc.Options{Stdin: []byte(strings.Join(paths, "\n"))})
	for _, p := range strings.Split(string(res.Stdout), "\x00") {
		if p = strings.TrimSpace(p); p != "" {
			out[p] = true
		}
	}
	return out
}

func runGit(parent context.Context, repo string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()

	res, err := proc.Run(ctx, "git", args, proc.Options{Dir: repo})
	if err != nil {
		msg := strings.TrimSpace(string(res.Stderr))
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return string(res.Stdout), nil
}

func parseHunkStart(header string) (int, int) {
	matches := hunkHeader.FindStringSubmatch(header)
	if len(matches) != 3 {
		return 0, 0
	}
	oldStart, _ := strconv.Atoi(matches[1])
	newStart, _ := strconv.Atoi(matches[2])
	return oldStart, newStart
}

func selectedLines(files []File, filePath string, startLine int, endLine int) []Line {
	if endLine < startLine {
		startLine, endLine = endLine, startLine
	}

	for _, file := range files {
		if file.Path != filePath {
			continue
		}
		selected := []Line{}
		for _, hunk := range file.Hunks {
			for _, line := range hunk.Lines {
				lineNumber := line.NewNumber
				if lineNumber == 0 {
					lineNumber = line.OldNumber
				}
				if lineNumber >= startLine && lineNumber <= endLine {
					selected = append(selected, line)
				}
			}
		}
		return selected
	}
	return nil
}
