package layergen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// defaultQuestionTimeout bounds one hunk-question answer. Questions are never
// retried automatically.
const defaultQuestionTimeout = 10 * time.Minute

// QuestionRequest asks one reviewer question against a review pass's saved
// ACP session.
type QuestionRequest struct {
	// Saved is the describe pass's session. Its Bin selects the adapter and
	// its Cwd is where the adapter must run (adapters key sessions by cwd).
	// An empty SessionID starts a fresh session.
	Saved ACPSession
	// ForkPrompt is sent when the saved session is forked.
	ForkPrompt string
	// FreshPrompt is sent when a fresh session is used instead: no saved
	// session, no fork capability, or a failed fork.
	FreshPrompt string
	// FreshCwd is the directory a fresh session runs in when Saved.Cwd is
	// unset or gone. Callers pass an empty directory so the agent reads
	// nothing from the repository.
	FreshCwd string
	// Timeout bounds the whole answer. Default 10m.
	Timeout time.Duration
	// Sink receives each answer chunk as it streams. Optional.
	Sink func(delta string)
}

// QuestionAnswer is the completed answer. Forked reports whether it came from
// a fork of the saved session; ForkErr carries why a fork was not used.
type QuestionAnswer struct {
	Text    string
	Forked  bool
	ForkErr string
}

// sinkFunc adapts a delta callback to the io.Writer the connection streams
// agent message chunks into.
type sinkFunc func(delta string)

func (f sinkFunc) Write(p []byte) (int, error) {
	if f != nil {
		f(string(p))
	}
	return len(p), nil
}

// AskQuestion answers one question over ACP. It launches the saved adapter,
// forks the saved session when the adapter advertises fork, and otherwise
// (or when the fork fails) starts a fresh session. Permissions and file reads
// follow the review-pass policy: read/search/think only, scoped to the cwd.
func AskQuestion(ctx context.Context, req QuestionRequest) (QuestionAnswer, error) {
	if req.Saved.Bin == "" {
		return QuestionAnswer{}, errors.New("question: no harness configured")
	}
	caps, err := harnessCaps(req.Saved.Bin)
	if err != nil {
		return QuestionAnswer{}, err
	}
	bin, args, err := acpCommand(RunnerConfig{Bin: req.Saved.Bin})
	if err != nil {
		return QuestionAnswer{}, err
	}
	cwd, err := questionCwd(req)
	if err != nil {
		return QuestionAnswer{}, err
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultQuestionTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conn, err := launchACP(ctx, bin, args, cwd, sinkFunc(req.Sink))
	if err != nil {
		return QuestionAnswer{}, err
	}
	defer conn.stop()

	agent, err := conn.initialize(ctx, caps.Name)
	if err != nil {
		return QuestionAnswer{}, err
	}

	out := QuestionAnswer{}
	sessionID := ""
	prompt := req.FreshPrompt
	if req.Saved.SessionID != "" && advertisesFork(agent) {
		forkRaw, err := conn.call(ctx, "session/fork", map[string]any{
			"sessionId":  req.Saved.SessionID,
			"cwd":        cwd,
			"mcpServers": []any{},
		})
		if err != nil {
			out.ForkErr = fmt.Sprintf("session/fork: %v", err)
		} else if sessionID, err = forkedSessionID(forkRaw); err != nil {
			out.ForkErr = err.Error()
		} else {
			out.Forked = true
			prompt = req.ForkPrompt
		}
	}
	if !out.Forked {
		sessionID, err = conn.newQuestionSession(ctx, caps.Name, cwd, req.Saved)
		if err != nil {
			return QuestionAnswer{}, err
		}
	}

	promptRaw, err := conn.call(ctx, "session/prompt", map[string]any{
		"sessionId": sessionID,
		"prompt":    []map[string]any{{"type": "text", "text": prompt}},
	})
	if err != nil {
		return QuestionAnswer{}, fmt.Errorf("%s ACP session/prompt: %w%s", caps.Name, err, conn.errTail())
	}
	var promptRes struct {
		StopReason string `json:"stopReason"`
	}
	_ = json.Unmarshal(promptRaw, &promptRes)
	if promptRes.StopReason != "" && promptRes.StopReason != "end_turn" {
		return QuestionAnswer{}, fmt.Errorf("%s ACP prompt stopped: %s", caps.Name, promptRes.StopReason)
	}
	conn.textMu.Lock()
	out.Text = conn.text.String()
	conn.textMu.Unlock()
	if strings.TrimSpace(out.Text) == "" {
		return QuestionAnswer{}, fmt.Errorf("%s ACP returned no agent message%s", caps.Name, conn.errTail())
	}
	return out, nil
}

// questionCwd picks the directory the adapter runs in: the saved session's
// cwd when it still exists, else the fresh directory.
func questionCwd(req QuestionRequest) (string, error) {
	if req.Saved.Cwd != "" {
		if st, err := os.Stat(req.Saved.Cwd); err == nil && st.IsDir() {
			return req.Saved.Cwd, nil
		}
	}
	if req.FreshCwd == "" {
		return "", errors.New("question: no working directory for a fresh session")
	}
	return req.FreshCwd, nil
}

// advertisesFork reports whether the agent declared sessionCapabilities.fork.
func advertisesFork(agent acpAgentCapabilities) bool {
	raw := agent.AgentCapabilities.SessionCapabilities.Fork
	return len(raw) > 0 && string(raw) != "null"
}

func forkedSessionID(raw json.RawMessage) (string, error) {
	var res struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", fmt.Errorf("session/fork response: %w", err)
	}
	if res.SessionID == "" {
		return "", errors.New("session/fork returned no sessionId")
	}
	return res.SessionID, nil
}

// newQuestionSession starts a fresh session in cwd, configured with the saved
// pass's model and reasoning effort.
func (c *acpConn) newQuestionSession(ctx context.Context, harness, cwd string, saved ACPSession) (string, error) {
	newRaw, err := c.call(ctx, "session/new", map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	})
	if err != nil {
		return "", fmt.Errorf("%s ACP session/new: %w%s", harness, err, c.errTail())
	}
	var session acpSession
	if err := json.Unmarshal(newRaw, &session); err != nil {
		return "", fmt.Errorf("%s ACP session/new response: %w", harness, err)
	}
	if session.SessionID == "" {
		return "", fmt.Errorf("%s ACP session/new returned no sessionId", harness)
	}
	if err := c.configureSession(ctx, harness, saved.Model, saved.Reasoning, session); err != nil {
		return "", fmt.Errorf("%s ACP configure: %w", harness, err)
	}
	return session.SessionID, nil
}
