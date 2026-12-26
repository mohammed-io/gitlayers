package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSpliceLines(t *testing.T) {
	tests := []struct {
		name       string
		data       string
		start, end int
		code       string
		want       string
		wantErr    error
	}{
		{name: "replace single line", data: "a\nb\nc\n", start: 2, end: 2, code: "B", want: "a\nB\nc\n"},
		{name: "replace multiline range with more lines", data: "a\nb\nc\n", start: 2, end: 2, code: "x\ny\nz", want: "a\nx\ny\nz\nc\n"},
		{name: "replace multiline range with fewer lines", data: "a\nb\nc\nd\n", start: 1, end: 3, code: "only", want: "only\nd\n"},
		{name: "delete range with empty code", data: "a\nb\nc\n", start: 2, end: 3, code: "", want: "a\n"},
		{name: "delete every line leaves empty file", data: "a\n", start: 1, end: 1, code: "", want: ""},
		{name: "trailing newline in code does not add a blank line", data: "a\nb\n", start: 1, end: 1, code: "x\n", want: "x\nb\n"},
		{name: "blank line code keeps one blank line", data: "a\nb\n", start: 1, end: 1, code: "\n", want: "\nb\n"},
		{name: "crlf file gets crlf replacement", data: "a\r\nb\r\nc\r\n", start: 2, end: 2, code: "x\ny", want: "a\r\nx\r\ny\r\nc\r\n"},
		{name: "crlf code is normalized", data: "a\r\nb\r\n", start: 2, end: 2, code: "x\r\ny", want: "a\r\nx\r\ny\r\n"},
		{name: "missing final newline stays missing", data: "a\nb", start: 2, end: 2, code: "B", want: "a\nB"},
		{name: "missing final newline with crlf stays missing", data: "a\r\nb", start: 2, end: 2, code: "B\nC", want: "a\r\nB\r\nC"},
		{name: "replace last line keeps missing final newline", data: "a\nb", start: 1, end: 2, code: "z", want: "z"},
		{name: "delete through end without final newline", data: "a\nb", start: 1, end: 2, code: "", want: ""},
		{name: "start zero rejected", data: "a\n", start: 0, end: 1, code: "x", wantErr: errBadLineRange},
		{name: "end before start rejected", data: "a\nb\n", start: 2, end: 1, code: "x", wantErr: errBadLineRange},
		{name: "end past last line rejected", data: "a\nb\n", start: 2, end: 3, code: "x", wantErr: errBadLineRange},
		{name: "start past last line rejected", data: "a\nb\n", start: 3, end: 3, code: "x", wantErr: errBadLineRange},
		{name: "phantom line after final newline rejected", data: "a\n", start: 2, end: 2, code: "x", wantErr: errBadLineRange},
		{name: "empty file rejects any range", data: "", start: 1, end: 1, code: "x", wantErr: errBadLineRange},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := spliceLines([]byte(tt.data), tt.start, tt.end, tt.code)
			if err != tt.wantErr {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && string(got) != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestResolveRepoFileRejectsEscapes(t *testing.T) {
	repo := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(repo, "linked.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, "linkeddir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, rel := range []string{"", ".", "..", "../secret.txt", "/etc/passwd", "linked.txt", "linkeddir/secret.txt", "sub", "linkeddir"} {
		t.Run("rejects "+rel, func(t *testing.T) {
			if _, err := resolveRepoFile(repo, rel); err != errBadFilePath {
				t.Fatalf("resolveRepoFile(%q) err = %v, want errBadFilePath", rel, err)
			}
		})
	}

	got, err := resolveRepoFile(repo, "main.go")
	if err != nil {
		t.Fatalf("regular file: %v", err)
	}
	if filepath.Base(got) != "main.go" {
		t.Fatalf("resolved %q, want main.go", got)
	}
}

func TestProjectApplySuggestionEndpoint(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	path := filepath.Join(repo, "apply.txt")
	if err := os.WriteFile(path, []byte("one\r\ntwo\r\nthree"), 0o644); err != nil {
		t.Fatal(err)
	}
	endpoint := scope(t, app) + "/apply-suggestion"

	post := func(body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		bs, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, endpoint, bytes.NewReader(bs))
		rec := httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := post(map[string]any{"filePath": "apply.txt", "startLine": 2, "endLine": 9, "code": "x"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("out-of-range end: got %d, want 400", rec.Code)
	}
	if rec := post(map[string]any{"filePath": "../outside.txt", "startLine": 1, "endLine": 1, "code": "x"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("path escape: got %d, want 400", rec.Code)
	}
	bs, _ := os.ReadFile(path)
	if string(bs) != "one\r\ntwo\r\nthree" {
		t.Fatalf("rejected request modified file: %q", bs)
	}

	if rec := post(map[string]any{"filePath": "apply.txt", "startLine": 2, "endLine": 3, "code": "TWO\nTHREE"}); rec.Code != http.StatusOK {
		t.Fatalf("valid apply: got %d: %s", rec.Code, rec.Body.String())
	}
	bs, _ = os.ReadFile(path)
	if string(bs) != "one\r\nTWO\r\nTHREE" {
		t.Fatalf("after apply got %q", bs)
	}
}
