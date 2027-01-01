# gitlayers handbook

gitlayers helps you read a code change before you ship it. It splits a diff into **layers**, one for each thing the change does. You read them in order, leave notes on the lines, and send the notes to your agent or to GitHub.

This handbook is built around the things you want to do. Skim the list and jump in.

- [Your first review](#your-first-review)
- [Choose what to review](#choose-what-to-review)
- [Project links](#project-links)
- [Set up the AI tool](#set-up-the-ai-tool)
- [Read a review well](#read-a-review-well)
- [Send notes to your agent](#send-notes-to-your-agent)
- [Review a GitHub pull request](#review-a-github-pull-request)
- [Review on your phone](#review-on-your-phone)
- [Keyboard](#keyboard)
- [Configuration](#configuration)
- [Commands](#commands)
- [Your data](#your-data)
- [When something goes wrong](#when-something-goes-wrong)
- [Reference for tool builders](#reference-for-tool-builders)

## Your first review

You need Git and Go 1.27 or later.

```sh
go install github.com/mohammed-io/gitlayers@latest
gitlayers doctor
gitlayers . --open
```

`doctor` checks your setup and tells you how to fix each problem. The last command reviews the changes you have not committed yet. It prints a link like this:

```txt
http://127.0.0.1:55492/gh/acme/api/overview
```

Keep that terminal open. The project stays in the list while the command runs. Press `Ctrl+C` to stop.

Run the same command in a second repository and it joins the first server. Both show up under **Projects**.

**Good habit:** review small and often. A review of one task is much easier than a review of a week.

## Choose what to review

| You want to read | Run |
|---|---|
| Changes you have not committed | `gitlayers .` |
| Your branch against main | `gitlayers . --base main...HEAD` |
| The last three commits | `gitlayers . --base HEAD~3..HEAD` |
| A GitHub pull request | Open **Projects** and paste its link |

The three dots in `main...HEAD` mean "since my branch left main". This is almost always what you want for a branch.

To read and comment with no AI at all:

```sh
gitlayers . --generate-layers=false
```

## Project links

Each project has a link you can read. It is also the project's ID in the API and the database.

| What you opened | Link |
|---|---|
| Default branch of a GitHub repo | `/gh/acme/api` |
| Another branch | `/gh/acme/api/tree/feature/login` |
| A pull request | `/gh/acme/api/pulls/332` |
| GitLab or Bitbucket | `/gl/group/repo`, `/bb/team/repo` |
| Another Git host | `/git/git.example.com/team/repo` |
| A repo with no remote | `/local/my-folder` |

Pages go on the end: `/overview`, `/files`, `/layers/2`, `/comments`, `/history` and `/blast-radius`.

Good to know:

- The name comes from the `origin` remote.
- A branch gets its own project, so switching branch gives you a new link.
- If two copies of a repo would get the same link, the second ends in `~2`.
- A link does not change later, even if you change the remote.
- Old links that start with `/project/` still work.

## Set up the AI tool

gitlayers has no model of its own. It runs a coding tool you already use, with your own sign-in. Install one of these:

| Tool | Name in config | Also do this |
|---|---|---|
| Antigravity | `agy` (the default) | Sign in to `agy` |
| Claude Code | `claude` | `npm install -g @agentclientprotocol/claude-agent-acp` |
| Codex | `codex` | `npm install -g @agentclientprotocol/codex-acp`, then `codex login` |
| OpenCode | `opencode` | Sign in to `opencode` |

You can also pick the tool and models in the app. Open **Settings** from the sidebar.

### What gets generated

A review runs in steps. Layers come first. The others run after it.

| Step | What you get | Can turn off |
|---|---|---|
| Layers | The changes grouped by what they do | No |
| Describe | A short note per file and change, plus a summary | Yes |
| Security | Risks, and where they reach (blast radius) | Yes |
| Review | Likely bugs and a few simpler ways | Yes |
| Diagrams | The flow a layer changes, drawn out | Yes |
| Dependency check | Odd changes in lock files. No AI. | Yes |

Steps start when you open a review. A diff that already has a run is not run again. If the code changes, a notice offers to generate again.

Large diffs are split into batches. If one step fails, retry that step alone. You do not pay for the rest twice.

**Good habit:** use a fast, cheap model for layers and descriptions. Save a strong model for security and review.

```toml
[harness]
name  = "opencode"
model = "your-fast-model"

[harness.review]
name  = "codex"
model = "your-strong-model"

[harness.diagrams]
enabled = false
```

### A second opinion

For the security and review steps, a second model can check the first. It is off by default.

```sh
gitlayers . --second-opinion auto
```

`auto` asks only when a result is worth checking. `always` asks every time, which costs more.

## Read a review well

1. **Read the summary.** It says what changed and why it matters.
2. **Take the layers in order.** Each one builds on the one before.
3. **Use Explain** when a change is not clear. You can also select lines and ask your own question.
4. **Comment on the line**, not on the file. Say what you want instead.
5. **Mark files as viewed** and layers as reviewed, so you can stop and come back.
6. **Check Files** at the end. It lists every file, so nothing hides in a layer.

A useful comment names the problem and the fix:

> This retries forever. Stop after three tries and return the last error.

A weak comment is just "hmm, retry?". Your agent will have to guess.

### Swipe review

Go through a layer one change at a time. Approve it, ask for a change, or skip it. Use keys, buttons or a swipe. Your choices are saved and can be undone.

### Findings are hints

Security and review notes come from a model. Read the line before you act. A clean result does not prove the code is safe.

## Send notes to your agent

Your agent talks to gitlayers over MCP. Add it once.

For Claude Code, put this in `.mcp.json`:

```json
{
  "mcpServers": {
    "gitlayers": { "command": "gitlayers", "args": ["mcp"] }
  }
}
```

For OpenCode, in `opencode.json`:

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

Then ask:

> Request a code review of this repo, and wait for my notes.

### How the loop works

1. The agent starts a review and your browser opens.
2. The agent calls `wait_for_review`. It does not need to keep checking.
3. You read and comment. Ask a question and the agent answers it in the page.
4. Press **Send to agent** on one note, or on several. Notes you do not send stay private.
5. The agent makes the change and reports what it tested.
6. You check it. Accept it, or reopen it with a reason.

**Submit review** is the other way to finish. It hands over your open comments as one review.

Claude Code moves a wait longer than two minutes into the background. Other agents may hold the turn until you act, or give up at their own time limit. If that happens, ask them to call again.

### MCP tools

| Tool | What it does |
|---|---|
| `request_code_review` | Starts a review and returns its ID. Asks which AI tool to use if none is set. |
| `wait_for_review` | Waits until you ask, send or submit. Returns `timeout` after 25 minutes by default. |
| `get_pending_events` | Returns new events at once, without waiting. |
| `get_feedback` | The notes you sent that are still open. |
| `get_review_result` | The latest review you submitted. |
| `get_review_progress` | Which changes you approved, rejected or asked about. Read only. |
| `submit_explanation` | Answers your question in the page. |
| `mark_feedback_applied` | Closes a note, with what was changed and tested. |
| `resolve_feedback` | Marks a note as done. |
| `cancel_review` | Drops a review. Your comments are kept. |

If the code changed after you wrote a note, the agent is told it may be out of date.

## Review a GitHub pull request

Sign in with the GitHub CLI once:

```sh
gh auth login
```

Then open **Projects** and paste a link, such as `https://github.com/acme/api/pull/332`. You can also swap `github.com` for your local address:

```txt
http://127.0.0.1:55492/acme/api/pulls
http://127.0.0.1:55492/acme/api/pull/332
```

There you can read the description, talk and checks. You can review the change in layers, post comments, ask for reviewers and merge.

gitlayers reads the pull request through GitHub. It does not touch your own checkout. GitHub will not send very large pull requests as one diff. For those, gitlayers makes a partial copy in its own cache. It is removed after 14 unused days, or when you close the project. See **Settings**, then **Storage**.

To use a token instead of `gh`:

```sh
export GITLAYERS_GITHUB_SOURCE=api
export GH_TOKEN=...
```

## Review on your phone

1. Press the phone button.
2. Pick **Cloudflare** or **Tailscale**. If the program is missing, gitlayers offers to install it.
3. Scan the QR code.

Press the button on one project and the phone sees only that project.

A phone can read, comment and decide. It cannot change settings, install things, run agents or act on GitHub. Live streaming is off on the phone, so reload to see new results.

**Be careful:** the QR code holds the key. Do not share a screenshot of it. Turn the link off when you are done. With Cloudflare, Cloudflare can see the traffic. Tailscale stays inside your own network.

## Keyboard

Hold `Cmd` (or `Ctrl`) to see the keys on screen.

| Where | Key | What it does |
|---|---|---|
| Anywhere | `Cmd+K` | Search files and layers |
| Anywhere | `Esc` | Close what is open |
| Swipe review | `A` or `→` | Approve |
| Swipe review | `R` or `←` | Ask for a change |
| Swipe review | `S` | Skip |
| Swipe review | `Shift` + `←` `→` | Move between changes |
| Writing a comment | `Cmd+Enter` | Save |
| Files | `J` `K` | Move down and up |
| Files | `Shift` + `J` `K` | Select more lines |
| Files | `C` | Comment |
| Files | `H` `L` | Fold and unfold a file |
| Projects | `/` | Jump to the repo box |

## Configuration

Write a starter file:

```sh
gitlayers init      # this repo: .gitlayers/config.toml
gitlayers init -g   # you: ~/.gitlayers/config.toml
```

The order is: command flag, repo file, your file, environment, default. The first one that is set wins. A misspelled key is an error, so typos do not hide.

```toml
[server]
addr = "127.0.0.1:55492"

[db]
path = "~/.gitlayers/gitlayers-v2.db"

[harness]
name      = "agy"     # agy | claude | codex | opencode
model     = "gemini-3.8-flash-low"
reasoning = ""        # empty means the tool's own default
timeout   = "30m"

[harness.security]
for_engineer = true   # explain for someone new to the project

[harness.deps]
enabled = false

[second_opinion]
mode = "off"          # off | auto | always
```

Steps are `layers`, `describe`, `security`, `review`, `diagrams` and `deps`. Writing for a new engineer is on for layers, describe and diagrams, and off for the rest.

Do not put secrets in this file. If you commit the repo file, your whole team shares it.

### Environment

| Variable | Use |
|---|---|
| `GITLAYERS_DB` | Database file |
| `GITLAYERS_LOG` | `debug`, `info`, `warn` or `error` |
| `LAYER_BIN`, `LAYER_MODEL` | AI tool and model for all steps |
| `LAYERS_BIN`, `DESCRIBE_BIN`, `SECURITY_BIN`, `REVIEW_BIN`, `DIAGRAMS_BIN` | Tool for one step |
| `LAYERS_MODEL` and friends | Model for one step |
| `REASONING` | Effort for all steps |
| `SECOND_OPINION` | `off`, `auto` or `always` |
| `GH_TOKEN`, `GITHUB_TOKEN` | GitHub token |
| `GITLAYERS_GITHUB_SOURCE` | `gh` or `api` |
| `GITLAYERS_PULLS_DIR` | Where pull request copies are kept |
| `NO_COLOR` | Plain terminal output |

## Commands

| Command | What it does |
|---|---|
| `gitlayers <repo>` | Review a repo in the browser |
| `gitlayers app [<repo>]` | The same in a Mac window |
| `gitlayers layers <repo>` | Generate review files with no UI |
| `gitlayers findings <repo>` | Print findings |
| `gitlayers comments <repo>` | Print your comments |
| `gitlayers status` | What the server holds |
| `gitlayers doctor [<repo>]` | Check your setup |
| `gitlayers init` | Write a config file |
| `gitlayers mcp` | Serve your agent |
| `gitlayers stop` | Stop the server |
| `gitlayers sweep` | Remove data for deleted branches |
| `gitlayers prune` | Remove old runs |

Common flags for `gitlayers <repo>`:

| Flag | What it does |
|---|---|
| `--open` | Open the browser |
| `--base <range>` | Review a range |
| `-a <host:port>` | Use another address |
| `--db <file>` | Use another database |
| `--generate-layers=false` | Skip the AI steps |
| `--clear-cache` | Drop saved results first |

Run `gitlayers <command> --help` for the full list.

Some recipes:

```sh
# Only the worst findings, for a script
gitlayers findings . --severity critical,major --json

# Your comments as JSON
gitlayers comments . --json

# See what would be removed, then remove it
gitlayers stop
gitlayers sweep --merged
gitlayers sweep --merged --live
```

`findings`, `comments` and `status` need a running server. `sweep` and `prune` need it stopped.

## Your data

Everything lives in one SQLite file, `~/.gitlayers/gitlayers-v2.db`. There is no account and no gitlayers server on the internet.

What leaves your machine:

- **Generating a review** sends the diff and related files to the AI tool you chose.
- **GitHub features** talk to GitHub.
- **The phone link** opens a tunnel, only after you press it.

**Back up:** stop the server, then copy the database file. To restore, put it back.

**Cleanup** happens on its own. Data for deleted branches is removed when the server starts. Each project keeps its newest 20 runs, and any run from the last 30 days. Your comments are kept.

**Closing a project** in the app deletes its reviews and comments. It does not touch your code.

### Security

The server has no login. It listens on your machine only, and refuses requests that name another host. `--allow-remote` removes that protection, so use it only on a network you trust.

A diff from a stranger can try to steer the model. AI tools differ in how tightly they can be locked down. For code you do not trust, use `agy` or `codex`, or turn generation off.

## When something goes wrong

Start with:

```sh
gitlayers doctor .
```

| You see | What to do |
|---|---|
| Address already in use | Another program has the port. Use `-a 127.0.0.1:55600`. |
| `database in use` | A server is running. Join it with `-a`, or `gitlayers stop`. |
| Not a Git repository | Run it inside a repo, or pass its path. |
| Nothing to review | Your changes may be committed. Try `--base main...HEAD`. |
| Nothing is generated | The diff already has a run, or the AI tool is not signed in. |
| "The code changed" | Generate again to match the new code. |
| A step failed | Open its log, then retry that step. |
| The agent cannot connect | Check that `gitlayers` is on your `PATH`. |
| An old link shows nothing | Open it from **Projects**. |

For more detail:

```sh
gitlayers . --log-level debug
GITLAYERS_PASS_LOGS=1 gitlayers layers .
```

## Reference for tool builders

### HTTP API

The web app uses this API. It may change between releases, so prefer MCP or `--json`.

`{id}` below is the project link without its first slash, such as `gh/acme/api`. You can send the slashes as they are, or encode them as `%2F`.

| Area | Paths |
|---|---|
| Health | `GET /api/health`, `GET /api/status` |
| Projects | `GET`, `POST /api/projects`; `DELETE /api/projects/{id}`; `POST .../heartbeat`; `GET .../live` |
| Reviews | `.../sessions`, `.../sessions/{sid}`, `.../events`, `.../submit-review`, `GET .../reviews` |
| Comments | `.../sessions/{sid}/feedback`, `.../send-to-agent`, `.../pending`, `.../applied`, `.../verify`, `.../resolve` |
| Questions | `.../explain`, `.../explanations`, `.../explanation-requests`, `.../hunks/{hid}/questions` |
| Changes | `.../sessions/{sid}/hunks`, `.../progress`, `.../hunks/{hid}/decision` |
| Layers | `.../change-stack/overview`, `revision`, `layers/{n}`, `files`, `blast` |
| Generation | `.../change-stack/pipeline`, `log`, `inputs`, `retry`, `stop`, `stream` |
| Pull requests | `/api/pulls/resolve`, `open`, `detail`, `conversation`, `description`, `options`, `action`, `jobs`, `worktrees` |
| Settings | `/api/settings/models`, `/api/harnesses` |
| Phone link | `/api/tunnel` (this computer only) |

### Events

Each event has a growing `seq` number. Pass the last one you saw to get what is new.

| Event | Meaning |
|---|---|
| `explanation_requested` | You asked about some lines |
| `explanation_submitted` | An answer arrived |
| `review_submitted` | You submitted a review |
| `feedback_sent` | You sent notes to the agent |
| `feedback_applied` | The agent closed a note |
| `feedback_verified` | You accepted or reopened it |

### Building from source

```sh
git clone https://github.com/mohammed-io/gitlayers.git
cd gitlayers
make setup
```

For live reload, run these in two terminals and open `http://127.0.0.1:55491`:

```sh
make go-watch REPO=/path/to/repo
make web-dev
```

Before sending a change, run `make test`, `make vet`, and `npm test` in `internal/server/web`.
