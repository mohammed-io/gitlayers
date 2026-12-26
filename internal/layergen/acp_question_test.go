package layergen

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// questionFakeScript is a test-only ACP adapter. It logs every request it
// receives (method, sessionId, cwd, prompt) to LOG, streams the answer in two
// chunks, and can advertise fork or fail it. No real harness is contacted.
const questionFakeScript = `#!/usr/bin/env python3
import sys, json
LOG = __LOG__
ADVERTISE_FORK = __ADVERTISE_FORK__
FORK_FAILS = __FORK_FAILS__

def send(obj):
    sys.stdout.write(json.dumps(obj) + "\n")
    sys.stdout.flush()

def log(entry):
    with open(LOG, "a") as f:
        f.write(json.dumps(entry) + "\n")

for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    msg = json.loads(line)
    method = msg.get("method")
    i = msg.get("id")
    params = msg.get("params", {})
    if method == "initialize":
        caps = {"sessionCapabilities": {"fork": {}}} if ADVERTISE_FORK else {}
        send({"jsonrpc": "2.0", "id": i, "result": {"protocolVersion": 1, "agentCapabilities": caps}})
    elif method == "session/fork":
        log({"method": method, "sessionId": params.get("sessionId"), "cwd": params.get("cwd")})
        if FORK_FAILS:
            send({"jsonrpc": "2.0", "id": i, "error": {"code": -32000, "message": "fork refused"}})
        else:
            send({"jsonrpc": "2.0", "id": i, "result": {"sessionId": "forked-1"}})
    elif method == "session/new":
        log({"method": method, "cwd": params.get("cwd")})
        send({"jsonrpc": "2.0", "id": i, "result": {"sessionId": "fresh-1", "configOptions": []}})
    elif method == "session/prompt":
        text = params.get("prompt", [{}])[0].get("text", "")
        log({"method": method, "sessionId": params.get("sessionId"), "prompt": text})
        for chunk in ["Hel", "lo"]:
            send({"jsonrpc": "2.0", "method": "session/update", "params": {"sessionId": params.get("sessionId"), "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": chunk}}}})
        send({"jsonrpc": "2.0", "id": i, "result": {"stopReason": "end_turn"}})
    elif i is not None:
        send({"jsonrpc": "2.0", "id": i, "error": {"code": -32601, "message": "unknown method"}})
`

type questionLogEntry struct {
	Method    string `json:"method"`
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd"`
	Prompt    string `json:"prompt"`
}

func writeQuestionFake(t *testing.T, advertiseFork, forkFails bool) (bin, logPath string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake ACP adapter is unix-only")
	}
	dir := t.TempDir()
	logPath = filepath.Join(dir, "calls.jsonl")
	bin = filepath.Join(dir, "codex-acp-stub")
	script := strings.NewReplacer(
		"__LOG__", pyQuote(logPath),
		"__ADVERTISE_FORK__", pyBool(advertiseFork),
		"__FORK_FAILS__", pyBool(forkFails),
	).Replace(questionFakeScript)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, logPath
}

func pyBool(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

func readQuestionLog(t *testing.T, path string) []questionLogEntry {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	defer f.Close()
	var out []questionLogEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e questionLogEntry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatalf("decode log line: %v", err)
		}
		out = append(out, e)
	}
	return out
}

// A question forks the saved pass session when the adapter advertises fork:
// the fork runs under the saved cwd, the prompt goes to the forked session,
// no fresh session is created, and the streamed chunks equal the answer.
func TestAskQuestionForksSavedSession(t *testing.T) {
	bin, logPath := writeQuestionFake(t, true, false)
	saved := t.TempDir()
	var deltas strings.Builder

	got, err := AskQuestion(context.Background(), QuestionRequest{
		Saved:       ACPSession{SessionID: "parent-1", Bin: bin, Cwd: saved},
		ForkPrompt:  "FORK-PROMPT",
		FreshPrompt: "FRESH-PROMPT",
		FreshCwd:    t.TempDir(),
		Sink:        func(d string) { deltas.WriteString(d) },
	})
	if err != nil {
		t.Fatalf("AskQuestion: %v", err)
	}
	if !got.Forked || got.ForkErr != "" || got.Text != "Hello" || deltas.String() != "Hello" {
		t.Fatalf("answer = %+v streamed %q, want forked Hello", got, deltas.String())
	}
	calls := readQuestionLog(t, logPath)
	if len(calls) != 2 || calls[0].Method != "session/fork" || calls[0].SessionID != "parent-1" || calls[0].Cwd != saved {
		t.Fatalf("calls = %+v, want fork of parent-1 under saved cwd then prompt", calls)
	}
	if calls[1].Method != "session/prompt" || calls[1].SessionID != "forked-1" || calls[1].Prompt != "FORK-PROMPT" {
		t.Fatalf("prompt call = %+v, want FORK-PROMPT on forked-1", calls[1])
	}
}

// A refused fork falls back to a fresh session with the fresh prompt, and the
// answer reports forked:false with the fork error. The fresh session runs in
// the saved cwd when it still exists.
func TestAskQuestionFallsBackWhenForkFails(t *testing.T) {
	bin, logPath := writeQuestionFake(t, true, true)
	got, err := AskQuestion(context.Background(), QuestionRequest{
		Saved:       ACPSession{SessionID: "parent-1", Bin: bin, Cwd: t.TempDir()},
		ForkPrompt:  "FORK-PROMPT",
		FreshPrompt: "FRESH-PROMPT",
		FreshCwd:    t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AskQuestion: %v", err)
	}
	if got.Forked || got.ForkErr == "" || got.Text != "Hello" {
		t.Fatalf("answer = %+v, want fresh Hello with fork error", got)
	}
	calls := readQuestionLog(t, logPath)
	last := calls[len(calls)-1]
	if last.Method != "session/prompt" || last.SessionID != "fresh-1" || last.Prompt != "FRESH-PROMPT" {
		t.Fatalf("last call = %+v, want FRESH-PROMPT on fresh-1", last)
	}
}

// Without a fork capability the adapter never sees session/fork. With no saved
// cwd, the fresh session runs in the fresh cwd.
func TestAskQuestionFreshWithoutForkCapability(t *testing.T) {
	bin, logPath := writeQuestionFake(t, false, false)
	freshCwd := t.TempDir()
	got, err := AskQuestion(context.Background(), QuestionRequest{
		Saved:       ACPSession{SessionID: "parent-1", Bin: bin},
		ForkPrompt:  "FORK-PROMPT",
		FreshPrompt: "FRESH-PROMPT",
		FreshCwd:    freshCwd,
	})
	if err != nil {
		t.Fatalf("AskQuestion: %v", err)
	}
	if got.Forked || got.ForkErr != "" {
		t.Fatalf("answer = %+v, want fresh without fork attempt", got)
	}
	for _, c := range readQuestionLog(t, logPath) {
		if c.Method == "session/fork" {
			t.Fatalf("fork attempted without capability: %+v", c)
		}
		if c.Method == "session/new" && c.Cwd != freshCwd {
			t.Fatalf("fresh session cwd = %q, want %q", c.Cwd, freshCwd)
		}
	}
}

func TestAskQuestionNeedsHarness(t *testing.T) {
	if _, err := AskQuestion(context.Background(), QuestionRequest{FreshCwd: t.TempDir()}); err == nil {
		t.Fatal("expected an error without a harness")
	}
}
