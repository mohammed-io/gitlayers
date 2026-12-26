package server

import (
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
		rec := httptest.NewRecorder()
		(&Server{}).installHarnessAdapter(rec, req)
		return rec.Code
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
