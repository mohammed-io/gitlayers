package mcp

import (
	"context"
	"slices"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/mohammed-io/gitlayers/internal/server"
)

const (
	// defaultWaitTimeout sits under the 30 minutes after which Claude Code
	// drops a silent stdio call.
	defaultWaitTimeout = 25 * time.Minute
	maxWaitTimeout     = 24 * time.Hour
	// waitPollInterval is how often the blocked call reads the local server's
	// event log. The model does not poll; this process does.
	waitPollInterval = time.Second
	// waitProgressInterval keeps clients with an idle timeout from dropping
	// the call.
	waitProgressInterval = 20 * time.Second
)

// wakeEventTypes are the reviewer's actions. The agent's own events
// (explanation_submitted, feedback_applied) never end a wait.
var wakeEventTypes = []string{
	"explanation_requested",
	"review_submitted",
	server.EventFeedbackSent,
	server.EventFeedbackVerified,
}

func (m *MCPServer) waitTool() (mcp.Tool, mcpserver.ToolHandlerFunc) {
	return mcp.NewTool("wait_for_review",
		mcp.WithDescription("Wait until the reviewer does something, then return the new events. This call blocks: use it right after request_code_review instead of polling. It returns status=events when the reviewer asks a question (explanation_requested), submits the review (review_submitted), sends comments (feedback_sent) or verifies or reopens applied feedback (feedback_verified). It returns status=timeout when nothing happened in time. Handle the events, then call it again with afterSeq set to the returned lastSeq. Stop calling once the user says the review is over."),
		mcp.WithString("sessionId", mcp.Required(), mcp.Description("Session ID from request_code_review")),
		mcp.WithInteger("afterSeq", mcp.Required(), mcp.Description("Last event sequence number processed. Use lastEventSeq from request_code_review first, then lastSeq from each result.")),
		mcp.WithInteger("timeoutSeconds", mcp.Description("How long to wait before returning status=timeout. Default 1500. Set it below your client's tool-call time limit if that is shorter.")),
	), m.handleWaitForReview
}

func (m *MCPServer) handleWaitForReview(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sessionID, err := req.RequireString("sessionId")
	if err != nil {
		return toolErr(err)
	}
	timeout := waitTimeout(req.GetInt("timeoutSeconds", 0))
	out, err := m.doWaitForReview(ctx, sessionID, int64(req.GetInt("afterSeq", 0)), timeout, progressReporter(ctx, req))
	if err != nil {
		return toolErr(err)
	}
	return toolOK(toJSON(out))
}

// waitTimeout turns the timeoutSeconds argument into a bounded duration.
func waitTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		return defaultWaitTimeout
	}
	return time.Duration(min(seconds, int(maxWaitTimeout/time.Second))) * time.Second
}

// progressReporter sends MCP progress notifications when the caller asked for
// them with a progress token, and does nothing otherwise.
func progressReporter(ctx context.Context, req mcp.CallToolRequest) func(elapsed time.Duration) {
	srv := mcpserver.ServerFromContext(ctx)
	if srv == nil || req.Params.Meta == nil || req.Params.Meta.ProgressToken == nil {
		return func(time.Duration) {}
	}
	token := req.Params.Meta.ProgressToken
	return func(elapsed time.Duration) {
		// A lost progress note only matters if the client then gives up, and
		// it reports that itself.
		_ = srv.SendNotificationToClient(ctx, "notifications/progress", map[string]any{
			"progressToken": token,
			"progress":      elapsed.Seconds(),
			"message":       "Waiting for the reviewer",
		})
	}
}

func (m *MCPServer) doWaitForReview(ctx context.Context, sessionID string, afterSeq int64, timeout time.Duration, progress func(time.Duration)) (any, error) {
	projectID, err := m.findSessionProject(ctx, sessionID)
	if err != nil {
		return nil, err
	}

	start := time.Now()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	poll := time.NewTicker(m.pollEvery)
	defer poll.Stop()
	report := time.NewTicker(m.progressEvery)
	defer report.Stop()

	for {
		events, err := m.sessionEvents(ctx, projectID, sessionID, afterSeq)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(events, wakesAgent) {
			return waitResult("events", sessionID, afterSeq, events), nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return waitResult("timeout", sessionID, afterSeq, events), nil
		case <-report.C:
			progress(time.Since(start))
		case <-poll.C:
		}
	}
}

func wakesAgent(event server.ReviewEvent) bool {
	return slices.Contains(wakeEventTypes, event.Type)
}

func waitResult(status, sessionID string, afterSeq int64, events []server.ReviewEvent) map[string]any {
	return map[string]any{
		"status":    status,
		"sessionId": sessionID,
		"events":    events,
		"count":     len(events),
		"lastSeq":   lastSeq(afterSeq, events),
	}
}

// lastSeq is the cursor to pass back: the newest sequence seen.
func lastSeq(afterSeq int64, events []server.ReviewEvent) int64 {
	for _, event := range events {
		afterSeq = max(afterSeq, event.Seq)
	}
	return afterSeq
}
