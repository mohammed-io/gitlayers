package server

import (
	"go.laravel.com/web"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallHarnessAdapter(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	npm := "#!/bin/sh\necho \"$@\" > " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, "npm"), []byte(npm), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	call := func(id, remote string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/harnesses/x/install", nil)
		req.SetPathValue("id", id)
		req.RemoteAddr = remote
		return (&Server{}).installHarnessAdapter(web.NewRequest(req)).Status
	}

	if code := call("claude", "192.0.2.1:5000"); code != http.StatusForbidden {
		t.Errorf("remote client = %d, want 403", code)
	}
	if code := call("evil; rm", "127.0.0.1:5000"); code != http.StatusNotFound {
		t.Errorf("unknown provider = %d, want 404", code)
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("npm ran for a rejected request")
	}
	if code := call("claude", "127.0.0.1:5000"); code != http.StatusNoContent {
		t.Fatalf("install = %d, want 204", code)
	}
	args, _ := os.ReadFile(log)
	if got := strings.TrimSpace(string(args)); got != "install -g @agentclientprotocol/claude-agent-acp" {
		t.Errorf("npm args = %q", got)
	}
}

func TestInstallHarnessAdapterFailureReturnsTail(t *testing.T) {
	dir := t.TempDir()
	npm := "#!/bin/sh\n" +
		"echo one >&2\n" +
		"echo two >&2\n" +
		"echo three >&2\n" +
		"echo four >&2\n" +
		"echo five >&2\n" +
		"echo six >&2\n" +
		"exit 7\n"
	if err := os.WriteFile(filepath.Join(dir, "npm"), []byte(npm), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	req := httptest.NewRequest(http.MethodPost, "/api/harnesses/x/install", nil)
	req.SetPathValue("id", "claude")
	req.RemoteAddr = "127.0.0.1:5000"
	res := (&Server{}).installHarnessAdapter(web.NewRequest(req))
	if res.Status != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", res.Status)
	}
	body := string(res.Body)
	if !strings.Contains(body, "npm install failed:") {
		t.Fatalf("body missing failure prefix: %q", body)
	}
	for _, want := range []string{"three", "four", "five", "six"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing tail line %q: %q", want, body)
		}
	}
	if strings.Contains(body, "one") || strings.Contains(body, "two") {
		t.Fatalf("body kept lines outside the four-line tail: %q", body)
	}
}

func TestInstallHarnessAdapterMissingNpmFails(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	req := httptest.NewRequest(http.MethodPost, "/api/harnesses/x/install", nil)
	req.SetPathValue("id", "claude")
	req.RemoteAddr = "127.0.0.1:5000"
	res := (&Server{}).installHarnessAdapter(web.NewRequest(req))
	if res.Status != http.StatusBadGateway || !strings.Contains(string(res.Body), "npm install failed:") {
		t.Fatalf("missing npm response = %d %q", res.Status, res.Body)
	}
}
