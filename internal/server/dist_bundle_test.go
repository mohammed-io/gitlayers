package server

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func zipBundle(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func TestSPAServesZipDistBundle(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	bundle := zipBundle(t, map[string]string{
		"index.html":    `<div id="root"></div><script src="/assets/app.js"></script>`,
		"assets/app.js": "console.log('bundle')",
	})
	app.dist = zipDistFS(bundle)
	if app.dist == nil {
		t.Fatal("expected zip bundle filesystem")
	}

	cases := []struct {
		name string
		path string
		want string
		code int
	}{
		{name: "root", path: "/", want: `id="root"`, code: http.StatusOK},
		{name: "asset", path: "/assets/app.js", want: "console.log('bundle')", code: http.StatusOK},
		{name: "spa route", path: "/reviews/123", want: `id="root"`, code: http.StatusOK},
		{name: "missing asset", path: "/assets/missing.js", code: http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			app.Handler().ServeHTTP(rec, req)
			if rec.Code != tc.code {
				t.Fatalf("GET %s returned %d, want %d: %s", tc.path, rec.Code, tc.code, rec.Body.String())
			}
			if tc.want != "" && !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("GET %s body missing %q: %s", tc.path, tc.want, rec.Body.String())
			}
		})
	}
}

func TestSPAFallsBackToPlaceholderWithoutDist(t *testing.T) {
	repo := makeRepo(t)
	app := newTestServer(t, repo)
	app.dist = nil

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / returned %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "make web-build") {
		t.Fatalf("expected placeholder shell, got %s", rec.Body.String())
	}
}

func TestZipDistFSRejectsInvalidInput(t *testing.T) {
	if fsys := zipDistFS([]byte("not a zip")); fsys != nil {
		t.Fatal("expected nil filesystem for invalid archive")
	}
	noIndex := zipBundle(t, map[string]string{"assets/app.js": "x"})
	if fsys := zipDistFS(noIndex); fsys != nil {
		t.Fatal("expected nil filesystem for archive without index.html")
	}
}
