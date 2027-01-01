<p align="center">
  <img src="./assets/appicon.svg" alt="" width="160" height="160">
</p>

<h1 align="center">gitlayers</h1>

<p align="center"><b>Your agent wrote 13,642 lines. Read them before you ship.</b></p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#features">Features</a> ·
  <a href="./HANDBOOK.md">Handbook</a>
</p>

`gitlayers` is a free, open source meta-harness for code review. It runs the coding agent you already use and helps you review any change: your agent's work, your own, or a GitHub pull request.

It opens a Git diff or a pull request as a short list of **layers**, one per thing the change does. Read them in order and comment on the exact lines. Send the comments back to your agent, or post them on the pull request.

![A layer: its diff, with every changed hunk listed beside it](./docs/images/layer.png)

## Install

You need Git and Go 1.27 or later.

```sh
go install github.com/mohammed-io/gitlayers@latest
```

To install a pinned version, run this instead:

```sh
go install github.com/mohammed-io/gitlayers@v0.3.0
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

You can also read diffs and comment without any AI tool. Use `--generate-layers=false`.

## Quick start

```sh
gitlayers /path/to/repo --open                        # your uncommitted changes
gitlayers /path/to/repo --open --base main...HEAD     # a branch
```

The page is at `http://127.0.0.1:55492`. Running the command again for another repository adds it to the same server. Each project has a readable link, such as `/gh/owner/repo`, `/gh/owner/repo/pulls/42` for a pull request, or `/local/folder` with no remote.

No account needed. It works with or without a pull request.

1. Open your repo or a GitHub pull request, and pick a layer.
2. Read the code, ask questions and comment on the lines you want changed.
3. Send your notes to your agent, or post them on the pull request. Check the agent's test evidence, or reopen the comment.

To send notes to an agent, [connect it over MCP](#connect-your-agent-mcp).

## Features

Read one layer at a time, then send your notes where they need to go.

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
Optional review and security checks pin notes to the lines they are about. Security checks also show a blast-radius view.

### Comments back to your agent
Comment on lines, then submit. Your agent reads the comments over MCP, applies them, and reports its test evidence, which you verify or reopen.

### GitHub pull requests
Open **Projects** to see pull requests and stacks. Or go to `/gh/owner/repo/pulls`, `/gh/owner/repo/stacks` or `/gh/owner/repo/pull/42`. Read the description, conversation and checks, and review the change in layers. Request reviewers, comment and merge from the same place. To post comments, gitlayers uses your signed-in `gh` account or the GitHub API.

### Desktop window
`gitlayers app [<repo>]` shows the same interface in a native window (macOS, needs Xcode Command Line Tools).

### Review on your phone
Press the phone button, scan the QR code and review from your phone. From a project it shares only that project. Connect through Cloudflare or your own Tailscale network.

See [how gitlayers compares](https://gitlayers.com/compare) with CodeRabbit, Greptile and the `/review` commands in coding agents.

## Privacy

The server listens on your machine only and stores everything in `~/.gitlayers/`. It has no account and no hosted service. The one exception is the phone link, off until you press it: it opens a tunnel that needs the key in the QR code. Through Cloudflare, Cloudflare can see that traffic. Generating a review sends your diff and related files to the AI tool you chose, and GitHub features talk to GitHub.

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
| `wait_for_review` | Waits until you ask a question, send comments or submit, then returns those events. The agent does not have to poll. |
| `get_pending_events` | Returns new events since `seq`, without waiting. This includes questions about a hunk (`explanation_requested`). |
| `get_review_result` | Returns the latest review sent, with open comments. Also says if it is out of date (`stale` and `staleReason`, plus a `warning` to pass on). |
| `get_review_progress` | Read only. Returns hunk priorities, decisions, questions and progress. Optional exact `filePath` filter. Progress totals still cover the whole review. |
| `get_feedback` | Returns the comments the reviewer sent to the agent ("Send to agent" gate), with fresh/stale anchors and session staleness; reopened comments include the reviewer's note and prior test evidence |
| `mark_feedback_applied` | Closes a sent comment after the agent makes the change. Saves the agent's note and optional `testEvidence`. Waits for the reviewer to check it. |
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

## Contributing

Found a bug or have an idea? [Open an issue](https://github.com/mohammed-io/gitlayers/issues). To set up the project and run the tests, see [Development](#development). Read [AGENTS.md](./AGENTS.md) before you send a pull request.

---

Made by [Mohammed Abdulkareem](https://github.com/mohammed-io) at [Qalam I/O](https://qalamio.com).
