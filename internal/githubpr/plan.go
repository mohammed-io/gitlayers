package githubpr

import (
	"fmt"
	"strings"

	"github.com/mohammed-io/letsreview/internal/gitdiff"
)

// Coordinate validation failure reasons (see GITHUB-API.md).
const (
	ReasonInvalidRange         = "invalid_range"
	ReasonFileNotInPR          = "file_not_in_pr"
	ReasonFilePatchUnavailable = "file_patch_unavailable"
	ReasonLineNotInDiff        = "line_not_in_diff"
	ReasonRangeSpansHunks      = "range_spans_hunks"
)

// CommentInput is one reviewer feedback comment to anchor on a PR diff.
type CommentInput struct {
	CommentID    string
	FilePath     string
	StartLine    int
	EndLine      int
	SideOverride string // optional LEFT/RIGHT
}

// Anchor is a validated GitHub review-comment coordinate.
type Anchor struct {
	Path      string
	Side      string
	Line      int
	StartLine int // 0 for single-line comments
	StartSide string
}

// CoordinateError explains why a comment cannot be anchored in a PR diff.
type CoordinateError struct {
	Reason string
	Err    error
}

func (e *CoordinateError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Reason
}

func coordinateErr(reason, format string, args ...any) *CoordinateError {
	return &CoordinateError{Reason: reason, Err: fmt.Errorf(format, args...)}
}

type fileCoords struct {
	filename string
	previous string
	newHunk  map[int]int
	oldHunk  map[int]int
	hasPatch bool
}

func buildFileCoords(file ChangedFile) *fileCoords {
	fc := &fileCoords{
		filename: file.Filename,
		previous: file.PreviousFilename,
		newHunk:  map[int]int{},
		oldHunk:  map[int]int{},
	}
	if strings.TrimSpace(file.Patch) == "" {
		return fc
	}
	// GitHub returns the hunk-only patch; wrap it in a synthetic unified
	// diff header so gitdiff.ParseUnified can number old/new lines.
	raw := "diff --git a/" + file.Filename + " b/" + file.Filename + "\n" +
		"--- a/" + file.Filename + "\n" +
		"+++ b/" + file.Filename + "\n" +
		strings.TrimRight(file.Patch, "\n") + "\n"
	files := gitdiff.ParseUnified(raw)
	if len(files) != 1 {
		return fc
	}
	for hunkIndex, hunk := range files[0].Hunks {
		for _, line := range hunk.Lines {
			switch line.Kind {
			case "add":
				fc.newHunk[line.NewNumber] = hunkIndex
			case "del":
				fc.oldHunk[line.OldNumber] = hunkIndex
			case "ctx":
				fc.newHunk[line.NewNumber] = hunkIndex
				fc.oldHunk[line.OldNumber] = hunkIndex
			}
		}
	}
	fc.hasPatch = len(files[0].Hunks) > 0
	return fc
}

func indexFiles(files []ChangedFile) map[string]*fileCoords {
	index := make(map[string]*fileCoords, len(files)*2)
	for _, file := range files {
		if file.Filename == "" {
			continue
		}
		fc := buildFileCoords(file)
		index[file.Filename] = fc
		if file.PreviousFilename != "" {
			if _, exists := index[file.PreviousFilename]; !exists {
				index[file.PreviousFilename] = fc
			}
		}
	}
	return index
}

// rangeInSide checks that start..end all live in one hunk on the given side.
// spans is true when both endpoints exist but in different hunks.
func rangeInSide(hunks map[int]int, start, end int) (ok bool, spans bool) {
	startHunk, startOK := hunks[start]
	endHunk, endOK := hunks[end]
	if !startOK || !endOK {
		return false, false
	}
	if startHunk != endHunk {
		return false, true
	}
	for line := start; line <= end; line++ {
		h, exists := hunks[line]
		if !exists {
			return false, false
		}
		if h != startHunk {
			return false, true
		}
	}
	return true, false
}

// NormalizeRange collapses missing endpoints to the other endpoint and
// orders start <= end.
func NormalizeRange(start, end int) (int, int, bool) {
	if start <= 0 && end <= 0 {
		return 0, 0, false
	}
	if start <= 0 {
		start = end
	}
	if end <= 0 {
		end = start
	}
	if start > end {
		start, end = end, start
	}
	return start, end, true
}

// PlanComment resolves one comment to a concrete GitHub inline comment
// anchor against the PR's changed files. Both endpoints of a multi-line
// range must lie in one diff hunk on the chosen side.
func PlanComment(files []ChangedFile, comment CommentInput) (Anchor, error) {
	if strings.TrimSpace(comment.FilePath) == "" {
		return Anchor{}, coordinateErr(ReasonInvalidRange, "comment %s has no file path", comment.CommentID)
	}
	start, end, ok := NormalizeRange(comment.StartLine, comment.EndLine)
	if !ok {
		return Anchor{}, coordinateErr(ReasonInvalidRange, "comment %s has no line anchor", comment.CommentID)
	}
	override := strings.ToUpper(strings.TrimSpace(comment.SideOverride))
	if override != "" && override != SideLeft && override != SideRight {
		return Anchor{}, coordinateErr(ReasonInvalidRange, "comment %s has invalid side %q", comment.CommentID, comment.SideOverride)
	}

	index := indexFiles(files)
	fc, found := index[comment.FilePath]
	if !found {
		return Anchor{}, coordinateErr(ReasonFileNotInPR, "comment %s file %q is not in the pull request diff", comment.CommentID, comment.FilePath)
	}
	if !fc.hasPatch {
		return Anchor{}, coordinateErr(ReasonFilePatchUnavailable, "comment %s file %q has no textual patch in the pull request", comment.CommentID, comment.FilePath)
	}

	choose := func(side string) (Anchor, bool, bool) {
		hunks := fc.newHunk
		if side == SideLeft {
			hunks = fc.oldHunk
		}
		ok, spans := rangeInSide(hunks, start, end)
		if !ok {
			return Anchor{}, false, spans
		}
		anchor := Anchor{Path: fc.filename, Side: side, Line: end}
		if start != end {
			anchor.StartLine = start
			anchor.StartSide = side
		}
		return anchor, true, false
	}

	if override != "" {
		anchor, ok, spans := choose(override)
		if ok {
			return anchor, nil
		}
		if spans {
			return Anchor{}, coordinateErr(ReasonRangeSpansHunks, "comment %s range %d-%d spans multiple diff hunks on the %s side", comment.CommentID, start, end, override)
		}
		return Anchor{}, coordinateErr(ReasonLineNotInDiff, "comment %s line range %d-%d is not in the pull request diff on the %s side", comment.CommentID, start, end, override)
	}

	// Default: new side (RIGHT) when valid, else old side (LEFT) for
	// deletion-only anchors / deleted files.
	if anchor, ok, _ := choose(SideRight); ok {
		return anchor, nil
	}
	if anchor, ok, _ := choose(SideLeft); ok {
		return anchor, nil
	}
	_, _, rightSpans := choose(SideRight)
	_, _, leftSpans := choose(SideLeft)
	if rightSpans || leftSpans {
		return Anchor{}, coordinateErr(ReasonRangeSpansHunks, "comment %s range %d-%d spans multiple diff hunks", comment.CommentID, start, end)
	}
	return Anchor{}, coordinateErr(ReasonLineNotInDiff, "comment %s line range %d-%d is not in the pull request diff", comment.CommentID, start, end)
}
