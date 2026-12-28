package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A question marks only the hunk it was raised on. The rest of the file keeps
// the concern as information, without asking a person to decide.
func TestSecurityQuestionMarksOnlyItsOwnHunk(t *testing.T) {
	tests := []struct {
		name, concern string
		want          map[string]bool // file:start -> asks for a decision
	}{
		{"concern with a line", `"files": ["main.go"], "line": 32`, map[string]bool{"main.go:1": false, "main.go:29": true, "gone.go:0": false}},
		{"deleted file", `"files": ["gone.go"], "line": 1`, map[string]bool{"main.go:1": false, "main.go:29": false, "gone.go:0": true}},
		{"older concern without a line", `"files": ["main.go"]`, map[string]bool{"main.go:1": true, "main.go:29": true, "gone.go:0": false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := makeRepo(t)
			body := "package main\n" + strings.Repeat("// line\n", 40)
			writeRepoFile(t, repo, "main.go", body)
			writeRepoFile(t, repo, "gone.go", "package main\n")
			run(t, repo, "git", "add", ".")
			run(t, repo, "git", "commit", "-m", "base")
			lines := strings.Split(body, "\n")
			lines[1], lines[31] = "// first change", "// second change"
			writeRepoFile(t, repo, "main.go", strings.Join(lines, "\n"))
			if err := os.Remove(filepath.Join(repo, "gone.go")); err != nil {
				t.Fatal(err)
			}

			findings := filepath.Join(t.TempDir(), "findings.json")
			if err := os.WriteFile(findings, []byte(`{"findings": [], "security": {"concerns": [{
				"id": "SEC-1", "title": "Links stay readable", "detail": "d", "severity": "High", "status": "Observed",
				`+tt.concern+`, "evidence": ["e-1"], "question": "Is that acceptable?"}]}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			app := newTestServer(t, repo, WithFindingsJSON(findings))
			path := scope(t, app)
			session := postJSON[Session](t, app.Handler(), path+"/sessions", map[string]string{"mode": "working"})
			catalog := decodeCanvas[HunkCatalog](t, canvasDo(t, app, http.MethodGet, path+"/sessions/"+session.ID+"/hunks", nil), http.StatusOK)

			got, asked := map[string]bool{}, 0
			for _, h := range catalog.Hunks {
				got[h.FilePath+":"+strconv.Itoa(h.StartLine)] = h.RequiresAttention
				if h.RequiresAttention {
					asked++
				}
				if strings.Contains(tt.concern, h.FilePath) && len(h.Risks) != 1 {
					t.Errorf("%s:%d lost the concern: %+v", h.FilePath, h.StartLine, h.Risks)
				}
			}
			if len(got) != len(tt.want) {
				t.Fatalf("hunks = %v, want %v", got, tt.want)
			}
			for k, want := range tt.want {
				if got[k] != want {
					t.Errorf("%s asks = %v, want %v", k, got[k], want)
				}
			}
			if catalog.Progress.AttentionTotal != asked {
				t.Errorf("attentionTotal = %d, want %d", catalog.Progress.AttentionTotal, asked)
			}
		})
	}
}

func writeRepoFile(t *testing.T, repo, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
