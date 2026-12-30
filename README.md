<p align="center">
  <img src="./assets/appicon.svg" alt="" width="160" height="160">
</p>

<h1 align="center">gitlayers</h1>

<p align="center"><b>Review what your AI agent wrote, in a browser, before it lands.</b></p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#features">Features</a> ·
  <a href="./HANDBOOK.md">Handbook</a>
</p>

`gitlayers` opens your Git diff as a short list of **layers**, one per thing the change does. Read them in order, comment on the exact lines, and send the comments back to your agent. No pull request needed.

![A layer: its diff, with every changed hunk listed beside it](./docs/images/layer.png)

## Install

You need Git and Go 1.27 or later.

```sh
go install github.com/mohammed-io/gitlayers@v0.2.0
```

Upgrading from v0.0.7 or earlier: your old review history is not carried over. The old database file is kept, and a new one is started.

Or build from source with [mise](https://mise.jdx.dev). `make setup` installs Go, Node and air, builds the web interface and runs `go install`:

```sh
git clone https://github.com/mohammed-io/gitlayers.git
cd gitlayers
make setup
```

Make sure that directory is on your `PATH`, then check your setup:

```sh
gitlayers doctor
```

### AI tool (for generated reviews)

Layers, explanations, findings and diagrams are written by a coding tool you already use. Install and sign in to at least one:

| Tool | Also install |
|---|---|
| Claude Code | `npm install -g @agentclientprotocol/claude-agent-acp` |
| Codex | `npm install -g @agentclientprotocol/codex-acp` |
| OpenCode | nothing |
| Antigravity (`agy`) | nothing |

Reading diffs and commenting work without any of them (`--generate-layers=false`).

## Quick start

```sh
gitlayers /path/to/repo --open                        # your uncommitted changes
gitlayers /path/to/repo --open --base main...HEAD     # a branch
```

The page is at `http://127.0.0.1:55492`. Running the command again for another repository adds it to the same server.

## Features

### Layers
The diff is grouped by capability instead of by folder, with product and test line counts kept apart. Each layer can be marked as reviewed, and each file as viewed.

### Swipe review
Go through a layer one hunk at a time: approve, reject, comment or skip, with keys, buttons or a swipe. Decisions are saved and can be undone.

![Swipe review on one hunk](./docs/images/swipe.png)

### Explanations and questions
**Explain** on any hunk, or select code and ask your own question. Answers stay attached to the hunk.

### Diagrams and screens
When a picture helps, a layer shows the flow it changes as a sequence diagram, or as low-fi screens with what is new highlighted.

![A layer's flow as a sequence diagram](./docs/images/diagrams.png)

### Findings and security
Optional review and security steps pin findings to the lines they are about, with a blast-radius view for security.

### Comments back to your agent
Comment on lines, then submit. Your agent reads the comments over MCP, applies them, and reports its test evidence, which you verify or reopen.

### GitHub pull requests
Open **Projects** to browse pull requests and stacks, or go to `/gh/owner/repo/pulls`, `/gh/owner/repo/stacks` or `/gh/owner/repo/pull/42`. Publishing comments uses your signed-in `gh` account or the GitHub API.

### Desktop window
`gitlayers app [<repo>]` shows the same interface in a native window (macOS, needs Xcode Command Line Tools).

## Privacy

The server listens on your machine only and stores everything in `~/.gitlayers/`. It has no account and no hosted service. Generating a review sends your diff and related files to the AI tool you chose, and GitHub features talk to GitHub.

## Connect your agent (MCP)

Add the server to your agent:

```json
{
  "mcpServers": {
    "gitlayers": { "command": "gitlayers", "args": ["mcp"] }
  }
}
```

This goes in `.mcp.json` for Claude Code. For OpenCode, add to `opencode.json`:

```json
{
  "mcp": {
    "gitlayers": { "type": "local", "command": ["gitlayers", "mcp"] }
  }
}
```

For Codex:

```sh
codex mcp add gitlayers -- gitlayers mcp
```

Then ask your agent to request a code review.

| Tool | What it does |
|------|-------------|
| `request_code_review` | Clarifies harness/model when unconfigured (`needs_input`) — harnesses: `agy`, `codex`, `opencode`, `claude` — then creates session, opens browser, echoes what runs + returns `sessionId` + `lastEventSeq` |
| `get_pending_events` | Non-blocking poll for new events since last `seq` (including hunk questions as `explanation_requested`) |
| `get_review_result` | Returns latest submitted review with unresolved comments, plus session staleness (`stale`/`staleReason` and a `warning` to relay when stale) |
| `get_review_progress` | Read-only hunk priorities, decisions, questions, and progress; optional exact `filePath` filter (progress totals remain session-wide) |
| `get_feedback` | Returns the comments the reviewer sent to the agent ("Send to agent" gate), with fresh/stale anchors and session staleness; reopened comments include the reviewer's note and prior test evidence |
| `mark_feedback_applied` | Closes a sent comment after applying it: resolves it, records the agent's note and optional `testEvidence`, and marks human verification pending |
| `resolve_feedback` | Marks a comment as resolved after agent applies the change |
| `submit_explanation` | Responds to an explanation request or hunk question (optional `requestId`) from the reviewer |
| `cancel_review` | Cancels a review session (deletes it server-side; comment history survives) |

## CLI

| Command | What it does |
|---|---|
| `gitlayers <repo>` | Serve a repository (`--open`, `--base`, `--addr`, `--db`) |
| `gitlayers app [<repo>]` | The same, in a native window |
| `gitlayers layers <repo>` | Generate the review files without the UI |
| `gitlayers findings <repo>` | Print findings (`--severity critical,major`) |
| `gitlayers comments <repo>` | Print reviewer comments (`--json`) |
| `gitlayers status` | Show what the running server holds |
| `gitlayers stop` | Stop the server |
| `gitlayers init` | Write a starter config (`-g` for the global one) |
| `gitlayers doctor` | Check the local setup |
| `gitlayers sweep` / `prune` | Clean up old data (dry run unless `--live`) |
| `gitlayers mcp` | Run the MCP server |

Keys in the browser: `Cmd/Ctrl+K` searches, clicking a changed line comments on it, `Cmd+Enter` saves, `Escape` closes.

Settings (tool, model and effort per step) are in the web settings page or in `~/.gitlayers/config.toml` and `<repo>/.gitlayers/config.toml`. All flags and keys are in the [HANDBOOK](./HANDBOOK.md).

## Development

You need Go 1.27+, Node with npm, and [`air`](https://github.com/air-verse/air) for Go live reload.

```sh
git clone https://github.com/mohammed-io/gitlayers.git
cd gitlayers
(cd internal/server/web && npm install)
go install github.com/air-verse/air@latest
```

Run the two halves in separate terminals, then open `http://127.0.0.1:55491`:

```sh
make go-watch REPO=/path/to/git/repo   # Go API on :55492, restarts on .go changes
make web-dev                           # Vite on :55491 with hot reload, proxies /api
```

Before sending a change:

```sh
make test
make vet
(cd internal/server/web && npm test && npm run build)
make build
```

`go build` embeds the web interface from `internal/server/web/dist`, which is not tracked. Release tags also commit it as `dist.zip`, so `go install` of a release needs no Node.

| Path | Contents |
|---|---|
| `.` | CLI commands |
| `internal/server` | HTTP API |
| `internal/server/web` | React interface |
| `internal/layergen` | AI generation steps and their prompts |
| `internal/store` | SQLite storage |
| `internal/mcp` | MCP server |
| `internal/gitdiff` | Git diff reading and parsing |

Project rules are in [AGENTS.md](./AGENTS.md), design rules in [DESIGN.md](./DESIGN.md) and [PRODUCT.md](./PRODUCT.md).

## License

gitlayers is free and open source under the [GNU AGPL 3.0](./LICENSE). You may use it at work. If you change it and let others use your version over a network, you must share your source.
