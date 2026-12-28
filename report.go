package main

// The terminal report: a header with a clickable review link, progress per
// pipeline pass, then the findings, worst first. It reads the same HTTP API as
// the web UI, so the process that owns the server and one that joins it print
// the same thing.

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/mohammed-io/letsreview/internal/version"
)

const (
	ansiBold   = "1"
	ansiDim    = "2"
	ansiRed    = "31"
	ansiGreen  = "32"
	ansiYellow = "33"
	ansiCyan   = "36"
)

// maxListed keeps the report on one screen; the browser has the rest.
const maxListed = 10

var reportPollEvery = time.Second

// termStyle adds color and hyperlinks on a terminal and nothing elsewhere.
type termStyle struct{ rich bool }

func (s termStyle) paint(code, text string) string {
	if !s.rich {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

// link is an OSC 8 hyperlink labelled with the URL itself, so a terminal
// without OSC 8 still shows (and usually auto-detects) the full address.
func (s termStyle) link(url string) string {
	if !s.rich {
		return url
	}
	return "\x1b]8;;" + url + "\x1b\\" + s.paint("4;"+ansiCyan, url) + "\x1b]8;;\x1b\\"
}

// clean drops control characters: titles, paths and errors come from model
// output and repositories, and must not carry terminal escapes.
func clean(text string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text))
}

func printHeader(w io.Writer, style termStyle, repo, branch, url string) {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(repo, home+string(os.PathSeparator)) {
		repo = "~" + strings.TrimPrefix(repo, home)
	}
	row := func(label, value string) string {
		return "  " + style.paint(ansiDim, fmt.Sprintf("%-8s", label)) + value + "\n"
	}
	out := "\n  " + style.paint(ansiBold, "letsreview") + " " + style.paint(ansiDim, version.Version) + "\n\n" +
		row("Repo", clean(repo))
	if branch != "" {
		out += row("Branch", clean(branch))
	}
	fmt.Fprint(w, out+row("Review", style.link(url))+"\n")
}

type reportPass struct {
	Name       string `json:"name"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error"`
}

type reportPipeline struct {
	Overall string       `json:"overall"`
	Passes  []reportPass `json:"passes"`
	Stale   *bool        `json:"stale"`
}

type reportItem struct {
	Severity string `json:"severity"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Title    string `json:"title"`
	Question string `json:"question"`
	security bool
}

type reportOverview struct {
	PR struct {
		TotalFiles int `json:"totalFiles"`
	} `json:"pr"`
	Stats struct {
		Files struct {
			Added   string `json:"added"`
			Removed string `json:"removed"`
		} `json:"files"`
	} `json:"overviewStats"`
	Findings []reportItem `json:"findings"`
	Concerns []struct {
		reportItem
		Files []string `json:"files"`
	} `json:"securityConcerns"`
}

// startReport follows the review in the background. The returned func stops it
// and waits for it.
func startReport(ctx context.Context, w io.Writer, addr, projectID string) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		followReview(ctx, w, termStyle{doctorColorEnabled(w)}, addr, projectID, projectURL(addr, projectID))
	}()
	return func() {
		cancel()
		<-done
	}
}

// followReview prints each pass as it settles, then the findings. It returns
// when the run is over or ctx ends; the server keeps running either way.
func followReview(ctx context.Context, w io.Writer, style termStyle, addr, projectID, url string) {
	base := "/api/projects/" + projectID + "/change-stack/"
	seen := map[string]bool{}
	var run reportPipeline
	for poll, failures := 0, 0; ; poll++ {
		run = reportPipeline{}
		switch err := fetchJSON(ctx, addr, base+"pipeline", &run); {
		case ctx.Err() != nil:
			return
		case err != nil:
			if failures++; failures >= 5 {
				fmt.Fprintf(w, "  Could not read the review status: %s\n", clean(err.Error()))
				return
			}
		default:
			failures = 0
			for _, p := range run.Passes {
				if line := passLine(style, p); line != "" && !seen[p.Name] {
					seen[p.Name] = true
					fmt.Fprint(w, line)
				}
			}
		}
		// A joined server starts its run just after the join, so an idle
		// first answer is not final.
		busy := run.Overall == "running" || run.Overall == "pending"
		if failures == 0 && !busy && (run.Overall != "idle" || poll >= 2) {
			break
		}
		if poll == 0 && busy {
			fmt.Fprintln(w, style.paint(ansiDim, "  Reviewing… this can take a few minutes."))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(reportPollEvery):
		}
	}
	var overview reportOverview
	// An idle pipeline has a report only when it serves findings from a file.
	if err := fetchJSON(ctx, addr, base+"overview", &overview); err != nil ||
		(run.Overall == "idle" && len(overview.Findings)+len(overview.Concerns) == 0) {
		return
	}
	fmt.Fprint(w, summary(style, run, overview, url))
}

func passLine(style termStyle, p reportPass) string {
	title := fmt.Sprintf("%-16s", clean(cmp.Or(p.Title, p.Name)))
	switch p.Status {
	case "done":
		took := (time.Duration(p.DurationMs) * time.Millisecond).Round(time.Second)
		return "  " + style.paint(ansiGreen, "✓") + " " + title + style.paint(ansiDim, took.String()) + "\n"
	case "failed":
		reason, _, _ := strings.Cut(p.Error, "; stderr:")
		reason, _, _ = strings.Cut(reason, "\n")
		if runes := []rune(reason); len(runes) > 160 {
			reason = string(runes[:160]) + "…"
		}
		return "  " + style.paint(ansiRed, "✗") + " " + title + style.paint(ansiRed, clean(reason)) + "\n"
	}
	return ""
}

// severity ranks both vocabularies the pipeline uses, worst first.
func severity(name string) (rank int, color string) {
	switch strings.ToLower(name) {
	case "critical":
		return 0, ansiRed
	case "high", "major":
		return 1, ansiRed
	case "medium", "minor":
		return 2, ansiYellow
	}
	return 3, ansiDim
}

func summary(style termStyle, run reportPipeline, o reportOverview, url string) string {
	items := o.Findings
	for _, c := range o.Concerns {
		item := c.reportItem
		item.security = true
		if len(c.Files) > 0 {
			item.File = c.Files[0]
		}
		items = append(items, item)
	}
	slices.SortStableFunc(items, func(a, b reportItem) int {
		ra, _ := severity(a.Severity)
		rb, _ := severity(b.Severity)
		return cmp.Compare(ra, rb)
	})

	var b strings.Builder
	if o.PR.TotalFiles > 0 {
		fmt.Fprintf(&b, "\n  %d file(s) changed  %s %s\n", o.PR.TotalFiles,
			style.paint(ansiGreen, o.Stats.Files.Added), style.paint(ansiRed, o.Stats.Files.Removed))
	}
	switch {
	case run.Overall == "failed":
		b.WriteString("\n  " + style.paint(ansiRed, "The review did not finish.") + " Retry it in the browser.\n")
	case run.Stale != nil && *run.Stale:
		b.WriteString("\n  " + style.paint(ansiYellow, "The code changed since this review.") + " Regenerate it in the browser.\n")
	}
	if len(items) == 0 {
		if run.Overall == "done" {
			b.WriteString("\n  " + style.paint(ansiGreen, "No findings.") + "\n")
		}
		return b.String()
	}

	counts, names, questions := map[string]int{}, []string{}, 0
	for _, item := range items {
		name := strings.ToLower(clean(item.Severity))
		if counts[name] == 0 {
			names = append(names, name)
		}
		counts[name]++
		if item.Question != "" {
			questions++
		}
	}
	b.WriteString("\n  " + style.paint(ansiBold, fmt.Sprintf("%d finding(s)", len(items))))
	for _, name := range names {
		_, color := severity(name)
		b.WriteString(" · " + style.paint(color, fmt.Sprintf("%d %s", counts[name], name)))
	}
	if questions > 0 {
		b.WriteString(" · " + style.paint(ansiCyan, fmt.Sprintf("%d need your decision", questions)))
	}
	b.WriteString("\n")

	for _, item := range items[:min(len(items), maxListed)] {
		_, color := severity(item.Severity)
		where := clean(item.File)
		if item.Line > 0 {
			where += fmt.Sprintf(":%d", item.Line)
		}
		label := strings.ToUpper(clean(item.Severity))
		if item.security {
			label += " · SECURITY"
		}
		fmt.Fprintf(&b, "\n  %s  %s\n    %s\n", style.paint(color, "● "+label), style.paint(ansiDim, where), clean(item.Title))
		if item.Question != "" {
			fmt.Fprintf(&b, "    %s %s\n", style.paint(ansiCyan, "? Your call:"), clean(item.Question))
		}
	}
	if more := len(items) - maxListed; more > 0 {
		fmt.Fprintf(&b, "\n  …and %d more\n", more)
	}
	fmt.Fprintf(&b, "\n  Open the full review: %s\n", style.link(url))
	return b.String()
}
