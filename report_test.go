package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// follow serves the pipeline answers in order (the last one repeats) with one
// overview, and returns what the terminal shows.
func follow(t *testing.T, style termStyle, overview string, pipeline ...string) string {
	t.Helper()
	every := reportPollEvery
	reportPollEvery = time.Millisecond
	t.Cleanup(func() { reportPollEvery = every })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/overview") {
			io.WriteString(w, overview)
			return
		}
		io.WriteString(w, pipeline[0])
		if len(pipeline) > 1 {
			pipeline = pipeline[1:]
		}
	}))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	followReview(ctx, &out, style, strings.TrimPrefix(srv.URL, "http://"), "p1", "http://ui/review")
	return out.String()
}

func TestReportShowsEachPassOnceThenFindingsWorstFirst(t *testing.T) {
	out := follow(t, termStyle{},
		`{"pr":{"totalFiles":3},"overviewStats":{"files":{"added":"+40","removed":"-2"}},
		  "findings":[{"severity":"minor","file":"b.go","line":7,"title":"Small thing"}],
		  "securityConcerns":[{"severity":"critical","files":["a.go"],"line":3,"title":"Secret leaks","question":"Is this endpoint public?"}]}`,
		`{"overall":"running","passes":[{"name":"layers","title":"Layering","status":"done","durationMs":32000},{"name":"security","status":"running"}]}`,
		`{"overall":"done","passes":[{"name":"layers","title":"Layering","status":"done","durationMs":32000},{"name":"security","title":"Security","status":"done","durationMs":61000}]}`)

	if strings.Count(out, "Layering") != 1 {
		t.Fatalf("a settled pass must print once:\n%s", out)
	}
	rest := out
	for _, want := range []string{"Reviewing…", "Security", "1m1s", "3 file(s) changed  +40 -2", "2 finding(s)", "1 need your decision",
		"CRITICAL · SECURITY  a.go:3", "Secret leaks", "Is this endpoint public?", "MINOR  b.go:7", "Small thing", "http://ui/review"} {
		_, after, found := strings.Cut(rest, want)
		if !found {
			t.Fatalf("missing %q (in order) in:\n%s", want, out)
		}
		rest = after
	}
	if strings.Contains(out, "\x1b") {
		t.Fatalf("plain output must carry no escapes:\n%q", out)
	}
}

func TestReportSaysWhyAReviewFailed(t *testing.T) {
	out := follow(t, termStyle{}, `{}`,
		`{"overall":"failed","passes":[{"name":"layers","title":"Layering","status":"failed","error":"layers pass: Prompt is too long; stderr: noise"}]}`)
	for _, want := range []string{"Prompt is too long", "did not finish"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "noise") || strings.Contains(out, "No findings") {
		t.Fatalf("no harness stderr, and a failed run is not a clean one:\n%s", out)
	}
}

func TestReportFlagsStaleAndCleanReviews(t *testing.T) {
	out := follow(t, termStyle{}, `{}`, `{"overall":"done","stale":true,"passes":[]}`)
	if !strings.Contains(out, "changed since this review") || !strings.Contains(out, "No findings.") {
		t.Fatalf("unexpected report:\n%s", out)
	}
	if out := follow(t, termStyle{}, `{"pr":{"totalFiles":3}}`, `{"overall":"idle","passes":[]}`); out != "" {
		t.Fatalf("without a review there is nothing to report:\n%s", out)
	}
}

func TestReportLinksOnTerminalsAndStripsForeignEscapes(t *testing.T) {
	overview, err := json.Marshal(map[string]any{"findings": []map[string]any{
		{"severity": "major", "file": "a.go", "title": "bad\x1b]52;c;x\atitle"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	out := follow(t, termStyle{rich: true}, string(overview), `{"overall":"done","passes":[]}`)
	if !strings.Contains(out, "\x1b]8;;http://ui/review\x1b\\") {
		t.Fatalf("the URL must be a hyperlink:\n%q", out)
	}
	if strings.Contains(out, "\x1b]52") || strings.Contains(out, "\a") {
		t.Fatalf("model text must not reach the terminal as escapes:\n%q", out)
	}
}
