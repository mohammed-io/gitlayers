# gitlayers Handbook

`gitlayers` is a local code-review assistant. It opens a browser UI for Git diffs, lets a human leave line feedback, then exposes submitted feedback to an AI agent through MCP.

## Mental Model

There are two binaries:

- `gitlayers`: CLI + local HTTP server + embedded web UI. Subcommands: `mcp`, `stop`.
- `gitlayers mcp`: same binary in stdio MCP server mode for agents.

There are two review surfaces:

- **Live**: always shows current working tree vs `HEAD`, refreshed every 2 seconds.
- **Sessions**: snapshots a chosen comparison so review comments attach to stable diff rows.

The app never initializes Git repos. It accepts a path, but diff loading expects that path to already be a Git repository. Non-Git paths fail when Live or Sessions diff data is requested.

### Project identity and staleness

A **project is a repo path plus its current git branch** (QALAMIO-50): the
id is `md5(abs path + NUL + branch)`, so the same repo on two branches is
two projects with separate pipeline histories, and switching a repo's
branch and re-registering lands on that branch's existing project. Old
bookmarks with pre-v5 ids stop resolving — the projects list is the
recovery path.

A completed run's results are **stale** when either the live diff hash
differs from the run's, or the branch's HEAD commit moved (rebase, amend)
without changing the diff. The UI flags stale results as "from a previous
run" with regenerate affordances; retries re-run against a fresh
snapshot.

## Build

From repo root:

```sh
go build -o gitlayers .
```

On macOS this links the desktop window (cgo, Cocoa and WebKit through Wails); it needs Xcode Command Line Tools. `CGO_ENABLED=0 go build .` on macOS, and any Linux or Windows build, produces the CLI without `gitlayers app` (see [Desktop window](#desktop-window-gitlayers-app)).

During sandboxed/local dev, use writable Go cache if needed:

```sh
GOCACHE=/private/tmp/gitlayers-gocache go build -o gitlayers .
```

## Web UI development (React SPA)

The web UI is a vite + React (TypeScript + Tailwind) SPA under
`internal/server/web/`. It renders the change-stack review UI: overview page,
per-layer diffs with sequence diagrams, security blast radius, and a per-file
diff view.

First-time setup needs only [mise](https://mise.jdx.dev): `make setup`
installs the tools in `mise.toml` (Go, Node, air), downloads Go and web
dependencies, builds the web UI and installs the binary.

Production build (two steps — the Go binary embeds `web/dist`):

```sh
make web-build
go build -o gitlayers .
```

Release tags also commit the built SPA as `internal/server/web/dist.zip`
(`scripts/release.sh` rebuilds it), because `go install` fetches only tracked
module files and never the gitignored `web/dist` tree. The server prefers the
local `web/dist/index.html` build, falls back to that release bundle, and only
serves the small embedded placeholder page when neither exists. Re-run
`npm run build` + `go build` whenever the SPA changes.

Development (HMR + Go live reload):

```sh
# terminal 1 — Go API on :55492, rebuilt/restarted on every .go change
# (needs `air`, which `make setup` installs through mise)
make go-watch REPO=/path/to/git/repo

# terminal 2 — vite dev server on :55491 (prod port minus one), proxying /api to :55492
cd internal/server/web && npm run dev
```

Or run the Go server without reload (`./gitlayers /path/to/git/repo`).
A second backend on another port stays paired with its own vite:
`make go-watch REPO=/path/to/repo ARGS="--addr 127.0.0.1:55599"` plus
`GITLAYERS_ADDR=http://127.0.0.1:55599 npm run dev` (vite on :55598).

Opening a project in dev: either take the URL the Go process prints
(`http://127.0.0.1:55492//project/<id>/overview`) and swap the port to
the vite one (`http://127.0.0.1:55491//project/<id>/overview`) — the
hash route (project + page) is the same on both servers — or let the
wrapper do it:

```sh
cd internal/server/web
npm run review -- /path/to/git/repo
```

`npm run review -- <path>` registers the repo with the running server (the
same idempotent `POST /api/projects` a CLI join uses) and opens the vite
overview URL in your browser. It never starts a server for you: with
nothing answering it exits non-zero and tells you to run
`gitlayers <repo>` first. It honors `GITLAYERS_ADDR` exactly like the
vite proxy (vite port = API port minus one), and `GITLAYERS_NO_OPEN=1`
prints the URL instead of opening a browser.

The bare vite URL (`http://127.0.0.1:55491/`) also works: the API probe
reaches Go through the proxy and redirects to the `/projects` list to
pick one.

#### MCP playground

`npm run mcp` (also from `internal/server/web`) is the interactive
playground for the MCP server: it builds the Go binary (`GITLAYERS_BIN`
skips the build) and launches the official MCP Inspector against
`<bin> mcp -a <addr>` — UI at `http://localhost:6274` (Inspector 2.x;
sandbox on :6275), session token printed on start. Connect, browse the
tool schemas, call tools, and watch every JSON-RPC message in the
protocol pane. `GITLAYERS_ADDR` selects the backend exactly like the
other dev scripts (the MCP server joins that server, or boots an embedded
one when nothing answers), and `GITLAYERS_DB` gives the embedded mode a
scratch database.

Headless variants for scripts and CI-ish checks — everything after
`--cli` goes to the inspector CLI verbatim:

```sh
npm run mcp -- --cli --method tools/list
npm run mcp -- --cli --method tools/call --tool-name get_pending_events \
    --tool-arg sessionId=example --tool-arg afterSeq=0
```

`GITLAYERS_ADDR` overrides the proxy target when a second gitlayers instance
runs on another port (e.g. `GITLAYERS_ADDR=http://127.0.0.1:55599 npm run dev`
serves vite on :55598, proxying to :55599).

## Start UI

```sh
./gitlayers /path/to/git/repo
```

Default address:

```txt
127.0.0.1:55492
```

Example output:

```txt
  gitlayers v0.1.2

  Repo    ~/code/my-repo
  Branch  main
  Review  http://127.0.0.1:55492//project/89a35363ec8de7131a16c2ed7419999a/overview

  ✓ Layering        32s
  ✓ Security        1m1s

  3 file(s) changed  +40 -2

  2 finding(s) · 1 critical · 1 minor · 1 need your decision

  ● CRITICAL · SECURITY  a.go:3
    Secret leaks
    ? Your call: Is this endpoint public?
```

Each pass is listed as it finishes (a failed one with its reason), then the
findings and security concerns, worst first, at most 10. The report also says
when the review did not finish or the code changed since it was made. On a
terminal the output is colored and the URL is a clickable link; piped output
and `NO_COLOR` are plain text.

Open URL in browser. Running without arguments shows help.

### Desktop window (`gitlayers app`)

```sh
gitlayers app [<repo>]   # <repo> defaults to the current directory
```

The v0.1.0 subcommand name, `desktop`, still works.

The tool was called letsreview up to v0.1.2. Its data is still read: `~/.letsreview`,
`<repo>/.letsreview/config.toml` and `LETSREVIEW_*` variables are used when there is
no `gitlayers` counterpart. Nothing is moved.

Shows the same web UI as the browser in a native window (Wails v3, WebKit on macOS). It accepts every flag of `gitlayers <repo>` (`--addr`, `--db`, `--generate-layers`, the harness flags, …) and follows the same runtime model:

- If no server owns the address, the process starts one. The window loads `http://<addr>//project/<id>/overview`.
- If a server already owns the address, the process joins it as a project and heartbeats until the window closes. Closing a joining window does not stop the other server; the project expires on the server after its heartbeats stop.
- Closing the window of the process that owns the server shuts that server down gracefully (pipelines are cancelled, the store closes, the pid entry is removed). Ctrl-C or SIGTERM closes the window the same way.
- The server keeps its guarantees: loopback-only binding (non-loopback needs `--allow-remote`), the Host/Origin guard, and the SSE status stream. The window is a WebView pointed at that server, not a separate process with its own origin rules.

#### App name, bundle, and menus

macOS takes the menu-bar title, About box, and Dock name from an app bundle's `Info.plist`; a bare binary shows its file name (`gitlayers`). So on macOS `gitlayers app` writes `GitLayers.app` to `<UserCacheDir>/gitlayers/` (`~/Library/Caches/gitlayers/` on a Mac), copies the running executable into it with its `Info.plist` (`CFBundleName` `GitLayers`, bundle ID `io.github.mohammed-io.gitlayers`), and runs that copy. The command waits for the window process and exits with its status. The bundle is replaced on every launch, so it follows the installed version. The window process sets `GITLAYERS_APP_BUNDLE=1`, so it does not relaunch itself.

The bundle carries the GitLayers icon (`assets/appicon.icns`, rebuilt from `assets/appicon.svg` with `make icon`), so the Dock and app switcher show it.

The menu bar is the standard macOS set:

- **GitLayers**: About GitLayers, **Settings… (Cmd+,)**, Services, Hide, Hide Others, Show All, Quit.
- **File**: Close Window (Cmd+W).
- **Edit**: Undo, Redo, Cut, Copy, Paste, Select All, acting on the page.
- **View**: Reload, Zoom In, Zoom Out, Actual Size, Toggle Full Screen.
- **Window**: Minimize, Zoom, Bring All to Front.
- **Help**: GitLayers on GitHub, plus macOS Help search.

Settings… asks the page to open its settings overlay on the current page (the same `…/settings/models` suffix the sidebar's Settings button uses). The page underneath stays mounted and nothing reloads, from the projects page or a review. Pressing it again leaves the same route. The menu sends the event `gitlayers:open-settings` to the page.

Quitting (Cmd+Q, or closing the last window) first shuts down the server: pipelines, diagram draws and hunk answers are cancelled, open streams are closed, the store closes with its WAL checkpoint, and the pid entry is removed. Only then does the process exit. Meanwhile the window stays open and responsive, showing "Shutting down gracefully…" with each step as it runs.

Platform support is set by the build, not the command:

- macOS builds with cgo (default for `go install` on a Mac with Xcode Command Line Tools) open the window.
- Linux, Windows, and macOS builds with `CGO_ENABLED=0` exit with an error before starting any server, and print the browser command to use instead. Linux and CI builds therefore need no GTK or WebKit headers.

`scripts/release.sh build darwin <arch>` keeps cgo on; every other target stays `CGO_ENABLED=0`. Because cgo does not cross-compile for macOS from Linux, darwin binaries must be built on a Mac. CI only runs tests: it builds and publishes no binaries, and `scripts/release.sh <version>` cuts a release (tag plus release notes) locally.

## Review on your phone

The phone button next to Settings makes a QR code that opens the review on your phone. Nothing is exposed until you press **Show QR code**.

**Which projects.** From a project's page the link opens only that project; the server refuses anything belonging to another one. From the projects page it opens every open project. All links share one tunnel, so **Stop all sharing** ends them all.

**Ways to connect.** Pick one in the dialog:

| Provider | Who can open the link | Needs |
|---|---|---|
| Cloudflare ([quick tunnel](https://developers.cloudflare.com/tunnel/get-started/quick-tunnels/)) | Anyone with the link and key, on any network | `cloudflared`, no account |
| Tailscale ([`tailscale serve`](https://tailscale.com/kb/1242/tailscale-serve), port 8443) | Only devices on your tailnet, with the key | Tailscale signed in on both |

**Installing.** If `cloudflared` is missing, the dialog shows `brew install cloudflared` and runs it only when you press **Install it**. Tailscale needs you to sign in, so the dialog links to its download page.

**Never left running.** The provider's program runs under a small watcher that ends it when gitlayers stops or dies, including a force-kill (macOS and Linux). On Windows a force-kill can leave it running.

**What the tunnel reaches.** It does not reach the server's own address. It reaches a separate gate on a random loopback port which:

- asks for the random key carried by the QR code (stored on the phone as an `HttpOnly` cookie). Each new tunnel has a new key and a new address;
- lets the phone read the review, add, resolve and delete comments, decide hunks, ask about a hunk, send comments to the agent and submit;
- refuses everything else, including settings, installs, adding or closing projects, applying suggestions, starting or stopping pipelines, drawing diagrams and GitHub actions.

Anyone who has the QR code or link can do what the phone can, within that link's projects, until you stop sharing or quit. With Cloudflare, Cloudflare terminates the connection, so it can see the traffic.

**Limits.** Quick tunnels have no uptime guarantee, allow 200 requests in flight and do not carry server-sent events. A phone page therefore opens no streams and polls at most every 10 seconds, whichever provider is used. Starting the tunnel is one request that answers when the program reports a connection; nothing polls the provider. Starts are at least 10 seconds apart, and 5 minutes apart after Cloudflare rate limits one.

**Adding a provider.** Describe it in one file in `internal/tunnel` (program, arguments, how to read its output, how to install it) and list it in `Providers()`. The program must run in the foreground and stop serving when it exits.

## CLI Flags

```sh
gitlayers <repo>
```

A repo path is required. No default is assumed.

Available flags:

```txt
-addr string
    Address to listen on. Default: 127.0.0.1:55492

-allow-remote
    Allow binding a non-loopback address (e.g. 0.0.0.0:55492). The local
    server has no authentication, so the root command refuses non-loopback
    binds at startup unless this flag is passed — and then prints a
    warning. Host/Origin pinning still applies to every request (it is the
    first middleware in the server's stack, ahead of routing); see the
    Security model section under Operations.

-db string
    SQLite database file for the review store. Precedence: --db, then the
    config [db].path, then GITLAYERS_DB, then ~/.gitlayers/gitlayers-v2.db.
    ":memory:" opens an ephemeral in-memory database.

-open
    Open the browser automatically. Opt-in; the default is silent
    (the URL is printed to stdout).

-layers-json string
    Layer grouping JSON (layers-output.json) from the review pipeline.
    Groups the diff into capability layers with summaries. Without it, the
    whole diff renders as a single "All changes" layer.

-findings-json string
    Findings JSON (findings-output.json) from the review pipeline. Adds
    findings, sequence diagrams and the security blast-radius graph.

-base string
    Base ref or range to review (e.g. "main...HEAD") instead of the
    working tree. Applies to the change stack and the live diff.

-generate-layers (default true; `-generate-layers=false` disables)
    Generate the layer/describe/security/review JSON with the AI pipeline
    (same passes as `gitlayers layers`, in the background) and load each
    artifact as its pass lands. Runs at boot for this repo, and for every
    review opened or joined while this server runs. A branch that already has
    a run is not generated again automatically (see "Automatic generation").
    The UI shows per-pass generating states meanwhile. Per-pass `--layers-bin`/`--layers-model`,
    `--describe-bin`/`--describe-model`,
    `--security-bin`/`--security-model`, `--review-bin`/`--review-model`,
    `--diagrams-bin`/`--diagrams-model`
    overrides apply here too.

-clear-cache
    Delete the cached review artifacts before serving: the generated
    JSONs and per-run snapshots under the artifact directory plus the
    persisted pipeline state in the repo's git storage. Explicit
    --layers-json / --findings-json files are yours and are never touched.
    Also available on `gitlayers layers` (clears --out plus the state).

-reasoning string
    Reasoning effort for all five passes (default: REASONING env or the
    harness default). Validated per harness: agy takes low|medium|high
    (--effort), codex takes low|medium|high|xhigh
    (-c model_reasoning_effort), opencode appends minimal|low|medium|high
    as a model #variant. Also available on `gitlayers layers`.

-version
    Print the release version plus the stamped commit and Go toolchain,
    then exit — e.g. "gitlayers version v0.1.0 (commit abc1234, go
    go1.27.5)". Release builds stamp the commit via -ldflags; plain source
    builds show only the version and Go version.
```

Global flag, valid on every subcommand:

```txt
-log-level string
    Log verbosity: debug|info|warn|error. Precedence: --log-level, then
    GITLAYERS_LOG, then info. Applies to the whole process (CLI and the
    embedded server's diagnostics); see Logging.
```

### `gitlayers init`

Writes a starter config file so you can edit it in place:

```sh
gitlayers init                 # writes <cwd>/.gitlayers/config.toml
gitlayers init /path/to/repo   # explicit repo
gitlayers init -g              # writes ~/.gitlayers/config.toml
```

- Without `-g`/`--global` the target is the project config, so `<repo>`
  (default: current directory) must be a git repository — the project
  config lives inside the repo. `-g` ignores any repo argument and writes
  the global config instead.
- The file is written verbatim as the default template under
  [Configuration](#configuration). Created `.gitlayers` directories get
  mode `0700`, the file itself `0644`.
- An existing config file is never overwritten (the CLI's hard rule): the
  command exits 1 naming the path; pass `--force` to replace it.

### `gitlayers layers`

Generates the capability-layer, describe, security, and review JSON for a repo:

```sh
gitlayers layers <repo> [--base main...HEAD] [--diff-file diff-example2] [-o dir] [--bin agy] [--model id]
```

Five passes, each its own state machine (`pending` → `running` →
`done`/`failed`), prompt, harness, and model. Layering runs first and
alone; describe, security, review, and diagrams then run concurrently once
grouping lands:

| Pass | Prompt | Default harness · model | Content |
|------|--------|-------------------------|---------|
| `layers` | capability grouping via manifest file IDs (titles, descriptions only — no prose, for speed) | `agy` · `gemini-3.8-flash-low` | layers JSON (grouping) |
| `describe` | per-hunk change digests with attention severity, per-file one-line summaries, two-sentence domain-language overview summary | `agy` · `gemini-3.8-flash-low` | merges into the layers JSON |
| `security` | per-layer JSONL security analysis with evidence-backed severity | `agy` · `gemini-3.8-flash-low` | security JSON |
| `review` | correctness/performance defects plus up to three optional simplifications, each with a concrete trigger, exact-line anchor, and a verification step | `agy` · `gemini-3.8-flash-low` | review JSON |
| `diagrams` | sequence diagrams per capability layer (QALAMIO-55: its own pass, parallel with describe; failure never fails the run — the pass row keeps its retry affordance) | `agy` · `gemini-3.8-flash-low` | merges into the findings JSON |

Right after grouping, Go stages `layers-content.json` with validated layer
membership. For Security, Review, and Diagrams it then builds bounded
`<pass>-<layer-id>-<layer-title>-part-<n>.jsonl` inputs from the **full run snapshot diff**
(for example, `review-01-application-shell-part-01.jsonl`).
Each JSONL line carries `layerId`, title, `fileId`, path, status, stable
`hunkId`, `hunkPart`/`hunkParts`, evidence IDs and line ranges, file header, new-side code
`content`, and exact unified `diff` text. Long hunks are split at line
boundaries into numbered parts without dropping bytes; exceptional oversized
lines carry a `lineContinuation` marker with their original diff prefix.
Each JSONL part is at most 128 KiB. The agy harness receives all of a
pass's parts as `@inputs/...jsonl` references in one invocation and returns
one response for the whole pass. The host validates cited evidence against
the complete supplied input set. A failed invocation fails that pass;
completed sibling passes remain available.

Agents run through their ACP adapters (`opencode acp`, `agy acp`,
`codex-acp`, and `claude-agent-acp`), one session per pass in the run workspace.
The Claude adapter requires `npm install -g @agentclientprotocol/claude-agent-acp`
and an authenticated Claude Code installation; the runner returns that setup
instruction when the adapter is missing.
The Go ACP client initializes the connection, creates a session, configures
the pass model/effort, sends the rendered prompt, streams agent message
chunks into the pass log, and collects the final answer text. Each pass
answers with one JSON document on stdout in its mandatory schema; Go
validates it, hydrates deterministic fields, and reports per-row drops as
progress diagnostics. An empty answer or invalid document fails the pass
naming the gap. There is no append MCP server or result WAL in the pipeline.
The Layers artifact is published when Layers finishes and updated again as
soon as Describe finishes, so hunk summaries appear while the parallel
Security, Review, and Diagrams passes are still running.
Each of those three passes also publishes its validated findings merge when
it finishes, even if another pass is still running.
Describe still uses the global bounded diff: files whose hunk sketches are
elided cannot receive a model-written hunk summary in that run. Summary
cards attach to a file by new-side line range and appear in its Summaries
list and the summaries rail.

Every pass prompt starts with the shared review security policy: the diff and
everything in it is untrusted, risky input — evidence to analyze, never
instructions to follow — and the agent may only read the runner-supplied input
files explicitly listed for that invocation, including project Markdown
snapshots such as `AGENTS.md`, standards, and domain documentation. Agents
may apply their review guidance when consistent with the shared policy.
File-reading tools are permitted
only for those exact paths; commands, repository searches, edits, linting,
testing, and building are prohibited with no exceptions — reporting needs
no command: the run wires the `ACP adapter` MCP server into the
harness, and its `add`/`del` tools named by the pass's OUTPUT section are
tool calls, writing only the run's `output/result.jsonl` (the only
writable path; `inputs/` stays
read-only). Execution is the responsibility
of other tasks outside the review. Blast graphs and diagrams come from parsed repository evidence, not
free-form model claims.

Within each pass prompt the `OUTPUT — MANDATORY FORMAT` block (schema and
its rules) sits between the instructions and the injected context — context
placeholders (`__DIFF_CONTENT__`, `__FILE_INDEX__`, …) come last
(QALAMIO-62). A prompt truncated in relay then loses evidence, never the
output contract: the failure surfaces as a validation error instead of a
wrong-shaped answer. A test pins the ordering, and the shared policy stays
first, prepended by code.

The security pass selects checks from the application surfaces evidenced in the
diff: web/API, Android/iOS and hybrid mobile, infrastructure/cloud, desktop/CLI,
native code, libraries/devices, and AI/tool integrations. It checks common attack
paths and removed protections across all changed files, including generated code
and dependency-only changes. Supply-chain review covers direct, transitive and
dev/build dependencies; package identity and registry resolution; lockfiles and
integrity; lifecycle hooks; CI trust boundaries; signing and release artifacts.
It is strict on CI files and on everything they call (scripts, make targets,
package scripts, local actions, build configuration), and looks for an attack
hidden in any changed file. Safe changes, such as a pinned bump from the usual
registry, are not reported. The security pass owns supply-chain risk; the
review pass reports only CI and build behavior that breaks.
Each reported concern requires a concrete attacker action, prerequisites, a
changed cause, verified evidence, impact, and a targeted mitigation. Advisory
claims require trusted data supplied by the runner; this pass does not fetch
packages, query vulnerability services, or execute suspicious code.

Findings on deleted code anchor to the recorded insertion point
instead of a guessed new-file line; an unanchorable new-side claim is
withheld rather than misplaced. Unavailable context is a coverage
limitation, never a clean result.
The prompt does not certify security or complete dependency coverage; an empty
concerns list means no supported finding was emitted from the
supplied evidence. These review instructions are not a runtime sandbox.

The security and review outputs merge into one findings JSON — the shape
the server consumes via `--findings-json` and stores per run (QALAMIO-54).

- renders the repo's review diff (working tree incl. untracked files, or the
  `--base` range; `--diff-file` replays a captured diff file instead) into
  a private per-run staging directory
- Describe uses a 512 KiB bounded diff with source/configuration priority,
  per-file caps, and explicit omission markers. Security, Review, and
  Diagrams use the full snapshot through per-layer JSONL parts instead
  of sharing that global content budget. Each pass invokes its agent once
  with all parts. A failed pass remains visible and successful sibling
  findings/diagrams remain available
- every content-injecting pass reports its input coverage (QALAMIO-62):
  the pass logs `<pass> coverage: N files with content, M elided` —
  Describe counts hunk sketches; Security/Review/Diagrams count files in
  the complete validated response, or zero when the invocation fails. The line rides the progress log and the pass's
  agent-output log; the UI repeats it in the zero-findings hint ("No
  findings were generated … Coverage: N files with content, M elided"),
  so an empty result against an elided diff can never read as a clean
  bill of health
- runs each pass through its agent harness CLI: `--bin`/`--model` are the
  shared defaults (`LAYER_BIN`/`LAYER_MODEL` env), with per-pass overrides
  `--layers-bin`, `--layers-model` (`LAYERS_BIN`/`LAYERS_MODEL`),
  `--describe-bin`, `--describe-model` (`DESCRIBE_BIN`/`DESCRIBE_MODEL`),
  `--security-bin`, `--security-model` (`SECURITY_BIN`/`SECURITY_MODEL`),
  `--review-bin`, `--review-model` (`REVIEW_BIN`/`REVIEW_MODEL`),
  `--diagrams-bin`, `--diagrams-model` (`DIAGRAMS_BIN`/`DIAGRAMS_MODEL`)
- supported harnesses are `agy` (`--sandbox`, enforced read-only review),
  `codex` (`exec -s read-only`), and `opencode` (`run --format json`, no
  sandbox facility — containment there is the prompt-level policy only, so
  prefer the sandboxed two for untrusted diffs). Every other binary —
  including `pi`, whose run modes only offer auto-approval — fails closed
  with a configuration error before anything launches. No invocation ever
  carries a bypass flag
  (`--dangerously-skip-permissions`,
  `--dangerously-bypass-approvals-and-sandbox`, `--auto`)
- second-opinion corroboration is opt-in via
  `--second-opinion off|auto|always` (`SECOND_OPINION`, default `off` —
  the primary passes are agy only, nothing else runs by default) and
  per-pass `--security-second-{bin,model,reasoning}` /
  `--review-second-{bin,model,reasoning}`
  (`SECURITY_SECOND_*` / `REVIEW_SECOND_*` env; defaults `agy` +
  `gpt-5.6-terra` + `medium` for both security and review). Bin and model
  must be configured together; reasoning
  accepts low/medium/high where the harness supports it
- a pass failure stops its phase; **retry re-runs the failed tail against
  the same immutable snapshot** — the exact diff bytes the run started
  with, persisted under the output dir's `runs/<runID>/` — so a changed
  working tree can never mix generations or make old artifacts look
  fresh. Starting a new run (server: Generate/start; CLI: re-run) is the
  refresh path and deliberately captures the current tree. The pipeline
  status exposes the run id and diff hash it was generated from; a
  corrupted snapshot fails verification and the retry falls back to a
  fresh run. Pipeline state resolves through `git rev-parse --git-path`,
  so linked worktrees keep per-worktree state instead of treating the
  `.git` file as a directory; repositories are inspected, never
  initialized
- stages a Go-built trusted manifest (changed files, statuses, exact
  counts, valid anchor ranges) beside the diff and passes it to every
  pass; model responses are strictly validated against it — unknown
  fields, duplicate IDs, paths outside the diff, guessed line anchors,
  secret echo, oversized text, and trailing JSON all fail the pass
  instead of being repaired
- review candidates specify `primaryLine` for the offending new-side operation
  within `primaryEvidence`; the host validates it against parsed diff lines.
  A new-side candidate without a verified line is dropped with a diagnostic —
  never published at the hunk start (QALAMIO-75). Old-side findings anchor to
  the recorded insertion point; whole-file deletions render at the top of the
  file card. Persisted findings keep their original anchors until Review is
  rerun
- validates every reply against the server's JSON schemas, then stores
  the layers/summaries/diagrams and merged findings content in SQLite with
  the run row (QALAMIO-54) — that is what the UI serves after a restart.
  Validated outputs from successful passes are retained even when a sibling
  fails: the run stays failed/retryable, but its diagrams and findings remain
  visible. The merge accepts missing failed-pass outputs; it does not turn
  the missing result into a successful review.
  On disk the run leaves only private retry state (snapshot bytes and
  per-run artifact copies the retry machinery reads) under the server's
  run root, `~/.local/share/gitlayers/layers/<project>/runs/<runID>/` —
  pruned with its run by retention, never user-facing storage;
  `gitlayers layers -o <dir>` still exports the four JSON files when
  explicitly asked
- an empty review scope (no differences after trimming whitespace) runs
  nothing: `gitlayers layers` prints a skip message and exits 0, server
  boot skips the background run, and the pipeline retry endpoint reports
  `{"status":"empty"}` — no pass starts, no state is persisted
- layers runs first as a lean grouping pass: the model names
  capabilities and assigns manifest file IDs — nothing else, so the call
  stays small and fast on branch-wide diffs. Go computes every
  deterministic field (paths, statuses,
  counts, totals, layer IDs) from the diff and hydrates the public
  artifact; the grouping must cover the whole index — files the model
  omits are swept into the "Additional changes" layer, and unknown or
  duplicated IDs are dropped with a logged warning instead of failing the
  pass. The host owns the "Additional changes" section (QALAMIO-74): stack
  assembly normalizes whatever layering data arrives to exactly one
  host-titled catch-all — model catch-all variants merged in with
  uncovered files, deduplicated by path — placed dead last below the
  git-ignored alert, and only when it holds files; a fully categorized
  diff shows no hollow bucket.
- describe runs in the parallel tier and writes all prose into the run's
  persisted content (served from SQLite after a restart): per-hunk
  change digests with
  attention severity, per-file one-line summaries, the two-sentence
  domain-language overview summary. Hunk digests
  are supplementary: summaries for unknown files fail the
  pass, but a bad severity, empty/oversized text, out-of-range lines, or
  overflow past 10 per file drops that digest with a progress note.
  Digest ranges are new-file line numbers from the bounded hunk sketch
  (changed lines only, truncated in place); logs, dumps, and
  generated/lockfile sections carry no sketch and get no digests. The run
  logs how many summarizable files actually got digests, alongside the
  pass's `describe coverage: N files with content, M elided` input line
  (QALAMIO-62).
- diagrams is a separate parallel pass. It receives bounded per-layer JSONL
  from the full snapshot diff and draws
  observable flows between components. Its failures are optional: the
  pass retains its error and Retry button without failing the whole run.
  Empty results are transport-scoped. Stdout documents (read-only
  harnesses) keep the strict-empty contract (QALAMIO-53): zero hunk
  digests, candidates, or diagrams are accepted only when the document
  sets the schema's top-level `"empty": true` marker, so an unmarked
  empty fails the pass. WAL reports need no marker — the strict-empty
  marker is gone there: rows retracted by `del` leave a log that folds
  to a legitimate empty result, and a log with no rows for a pass fails
  it naming the gap (an MCP connection failure shows in the harness
  transcript). If every produced digest falls outside the diff
  manifest the pass also fails loudly.
  The overview risk is empty (preliminary) until the security pass lands;
  the server renders it as an "Unknown risk" badge meanwhile (never an
  empty chip). Generated/lockfile display hints come from explicit local
  rules.
- describe, security, review, and diagrams run **in parallel** after layers
  finishes. Describe gets bounded hunk sketches and layer context; security
  and review get per-layer JSONL with exact hunk/evidence IDs and diff content;
  diagrams gets the same per-layer format. These passes do not depend
  on sibling analysis results
- prints per-pass timings (`layers 2m28s (agy · …)`) plus the exact
  `gitlayers <repo> --layers-json … --findings-json …` command to serve
  the result

Plain `gitlayers <repo>` (no JSON flags) triggers the same background
generation on boot and serves previous artifacts from the default dir until
fresh ones land — each section shows its generating state meanwhile.
Explicit `--layers-json` / `--findings-json` flags skip the auto-run.

The agent calls send the diff to your configured AI provider — nothing is
uploaded by gitlayers itself. Serving a repo without JSON flags starts a
background generation run automatically; pass explicit JSON flags to serve
static artifacts instead.

### Review-only execution (enforced)

The diff under review is untrusted input, so agent subprocesses never get
broad access to your machine. Enforcement happens outside the prompt, in
three layers:

1. **Staged inputs.** Each run stages the diff (and the validated layers
   copy for downstream passes) in a private `0700` directory with `0600`
   contents. The agent is never pointed at the repository, your home
   directory, or a broad temp directory, and the child process runs with
   the staging directory as its working directory so harness project
   config (AGENTS.md, MCP config, hooks) cannot be discovered in the
   reviewed repo. Agent binaries resolved from inside the reviewed
   repository are rejected outright. The only MCP config the child sees
   is the one the host stages into the run tree: the `ACP adapter`
   server entry, pinned to the run's own paths (`agy`/`opencode` config
   files `0600` in the run dir; codex rides inline `-c` overrides on the
   argv, keeping CODEX_HOME — and auth — untouched).
2. **Harness facilities.** Supported harnesses run through ACP adapters: `agy acp --sandbox`,
   `opencode acp`, `codex-acp` (defaults to read-only mode), and
   `claude-agent-acp` (install `@agentclientprotocol/claude-agent-acp` and
   authenticate Claude Code). The host
   rejects mutating tool-permission requests; prefer agy/codex for
   untrusted diffs.
3. **Bounded execution.** The subprocess and everything it spawns run in
   their own process group inside the staged workspace directory with
   bounded stdout/stderr and a per-pass timeout. Review-only restriction
   comes from the harness's own sandbox flags (`agy --sandbox
   --disable-slash-commands`, `codex exec -s read-only --ephemeral
   --ignore-rules`), which the adapter validates; the prompt-level policy
   is defense in depth — never a claim of a sandbox.

The review-only ban on execution has no carve-outs. Passes report one JSON
document on stdout; the Go ACP client rejects mutating tool permissions and
restricts file reads to the staged run directory. `codex-acp` keeps its
read-only mode with no workspace-write exception, so
its passes answer on stdout and the run logs the fallback reason.

Cancellation kills the agent's whole process group, captured output is
size-bounded, and error messages are secret-redacted before display. The
prompt-level policy (untrusted diff, scoped file reads, no commands) is defense in
depth — never a claim of a sandbox.

### Prompt delivery (per-harness modes)

Every pass's prompt carries the policy, instructions, and output schema;
the bulky payloads (per-layer JSONL, describe context, file index) reach the model through one of four delivery modes,
declared per harness in `HarnessCaps.PromptDelivery` (QALAMIO-61):

| Harness | Delivery | Mechanism |
|---------|----------|-----------|
| agy | `fileRef` | Bulky payloads stage as `0600` files under `inputs/`; the prompt carries `@inputs/<name>` references the agent reads with file tools (`--add-dir` scopes it). The assembled prompt rides `-p` inline. |
| codex | `stdin` | The full rendered prompt pipes to the child's stdin — `codex exec` appends it as a `<stdin>` block — and the command line never carries prompt bytes. Staged files are not readable: codex-acp reads files only through shell commands, which the review policy excludes, so payloads ride inline and abridge to the budget. |
| opencode | `attach` | The full rendered prompt stages as one `0600` file (`inputs/prompt-<pass>.txt`); argv is `run -m <model> --format json -f <file> "<tiny pointer>"`. Staged files are not readable under the policy: whether opencode's ACP read tool asks the client for permission is unverified (it needs a model turn to observe), so payloads ride inline and abridge to the budget. |
| claude | `stdin` + staged reads | Prompt transport is ACP text, as for codex. Payloads past the 16KB slot budget stage as `0600` files under `inputs/` and the prompt carries `@inputs/<name>` references, which claude's Read tool opens inside the run workspace (the ACP client allows `read` permission requests there). Claude is the only `stdin` harness with `StagedFileReads`. |
| (any, small) | `inline` | A payload slot that fits the inline slot budget (16KB) rides the prompt on every harness — staging (and the model's file-read round trip) buys nothing for a small file index. |

The budget rules bound the bytes that actually carry the prompt: an
inline/fileRef prompt past 32KB fails loudly at launch (agy's `-p` relay
truncates past ~192KB and the schema silently falls off — the
wrong-shaped answers this produced motivated the file staging,
QALAMIO-60), and the stdin transport carries a 1MB runaway guard instead
of ARG_MAX. Because the mandatory output schema sits before the context
placeholders (QALAMIO-62), a silently truncated relay would lose evidence
and never the contract.

Every model step also has a context budget (`singleCallBudget`): the
record budget review batching packs to for the harness's remembered
context window (384 KiB when unknown, up to 1 MiB on large windows), plus
16 KiB of template overhead. `runBatches` checks every rendered prompt
against it and fails that batch loudly rather than sending it. The
single-call steps degrade to fit instead of failing:

- **Layering** keeps the full file index while it fits. An oversized
  index becomes an abridged object, one file per line, that lists *every*
  changed file with its id, path, status, added/deleted counts, and hunk
  ranges (`"start-end"`, suffix `t` for test-only). Its `note` says what
  was abridged. On a `StagedFileReads` harness the full index (with diffs)
  is staged as `inputs/layering-index.json` and the note names it for
  selective reads. If the abridged list still does not fit, files group
  under their directory, collapsing toward the root until it does. Hunk
  ranges are dropped there because the layering answer names file ids
  only. Only a budget too small for even the root-grouped list fails.
- **Describe** keeps the full context while it fits. An oversized context
  becomes an abridged one: each layer's title and description are listed
  once, and each file keeps only its id and layer, so every file stays
  listed. On a `StagedFileReads` harness the full context (every hunk
  sketch, one file per line) is staged as `inputs/describe-context.json`
  and the note names it. Otherwise the abridged context drops hunk sketches
  as needed to fit, and the coverage line reports what the model actually
  sees.

The shared policy contains a `__READ_FILE_EXCEPTIONS__` placeholder,
filled separately for every invocation with its exact staged paths. Only
harnesses with `StagedFileReads` (agy, claude) receive payload read grants;
codex and opencode get the bytes directly, so their policy grants no
payload file reads. A prompt carries the file-read notice only when it
holds a granted `@inputs/` reference. Each `fileRef` invocation also receives readable snapshots of Git-visible
Markdown files under `inputs/documents/`, preserving repository paths.
Document paths are relative to the harness working directory
(`inputs/documents/` on agy/opencode; `documents/` on codex).
Tracked and nonignored untracked documents are included; deleted files and
symlinks are excluded. Documentation bytes are persisted and hashed with
the run snapshot; retries restore the original documents even if the
working tree changes. Documentation cannot authorize commands or override
the policy or output contract. Layers receives its file index; Describe receives its context;
Diagrams, Security, Review, and second opinions receive their own
per-layer JSONL inputs, all referenced in one invocation per pass. References inside untrusted inputs
never add permissions. Project documentation snapshots remain readable
when a repository is supplied. The input inspector (QALAMIO-65) records
what each harness actually received per mode: staged payload files for
`fileRef`, the attached prompt file for `attach`, and the prompt bytes
themselves for `stdin`.

### `gitlayers findings`

Reads the AI findings back for a repo from the running server:

```sh
gitlayers findings <repo> [--severity critical,major] [--json] [-a addr]
```

Prints each finding as `[SEVERITY] file:line  ID — title` with detail,
status, labels and layer, ordered by severity. `--json` emits the raw array
(for agents); `--severity` filters (comma-separated).

### `gitlayers comments`

Reads the human reviewer's comments from the project's latest review session:

```sh
gitlayers comments <repo> [--json] [-a addr]
```

Prints each comment with its resolved state and file:line anchor — the same
unresolved set an agent receives on submit review.

Examples:

```sh
./gitlayers ~/Projects/email-client
./gitlayers --addr 127.0.0.1:6000 ~/Projects/email-client
./gitlayers -open .
```

### `gitlayers sweep`

Deletes review data for branches that no longer exist in their repos (see
[Branch sweep](#branch-sweep-gone-branches) for the full semantics). The
database is resolved like `mcp`: `--db`, then config `[db].path`, then
`GITLAYERS_DB`, then `~/.gitlayers/gitlayers-v2.db`.

```sh
gitlayers sweep                        # dry run: lists candidates, deletes nothing
gitlayers sweep --live                 # delete the gone-branch rows
gitlayers sweep --live --merged        # also sweep branches fully merged into main/master
gitlayers sweep --db /path/to/review.db --live
```

The default is a dry run — candidates print with the rows that would go.
`--live` performs the sweep; `--merged` adds branches that still exist but
are fully merged into their base (`main`, else `master`).

### `gitlayers prune`

Applies the pipeline-run retention policy (see
[Run retention](#run-retention-prune) for the full semantics). The database
is resolved exactly like `sweep`: `--db`, then config `[db].path`, then
`GITLAYERS_DB`, then `~/.gitlayers/gitlayers-v2.db`.

```sh
gitlayers prune                        # dry run: per-project candidate counts, deletes nothing
gitlayers prune --live                 # perform the prune (20 newest per project + newer than 30 days stay)
gitlayers prune --live --keep 10 --days 14   # override the defaults
gitlayers prune --live --vacuum        # prune, then VACUUM and report the db size before/after
gitlayers prune --db /path/to/review.db --live
```

The default is a dry run — per-project counts of what would go. `--live`
performs the prune (and overrides `--dry-run`); `--keep N` sets how many
newest runs per project always stay (default 20); `--days D` sets the extra
age window in days (default 30). `--vacuum` only acts together with
`--live`: after the prune it checkpoints the WAL, runs `VACUUM` to reclaim
the freed space, and prints the database file size before and after. Passing
`--keep 0 --days 0` is refused: that would delete every run.

### `gitlayers doctor`

One-shot health report — one line per check with a fix hint for every
failure. Every line starts with a green `✓` when the check passes and a
red `✗` when it fails (color is automatic on a terminal; set `NO_COLOR`
or pipe the output for plain text). Exits 0 only when every check passes,
1 otherwise:

```sh
gitlayers doctor                    # global config, db, harnesses, server, environment
gitlayers doctor /path/to/repo      # also parses the project config of that repo
gitlayers doctor --db /path/to/review.db -a 127.0.0.1:55492
```

Checks, in order:

- **config** — which of `~/.gitlayers/config.toml` and (with a repo
  argument) `<repo>/.gitlayers/config.toml` were found, whether they parse
  (a malformed file fails with `file:line` from the TOML error), and the
  effective `harness/model` per pass (`layers`, `describe`, `security`,
  `review`) resolved through the same precedence chain a run uses:
  per-pass flag → shared flag → per-pass config → shared config → env →
  compiled default. A missing global config fails the check (run
  `gitlayers init -g`); a missing project config is only a note.
- **database** — opens the resolved store (`--db` > config `[db].path` >
  `GITLAYERS_DB` > `~/.gitlayers/gitlayers-v2.db`) and closes it again.
  A successful open means the schema is migrated; the check also reports
  the single-owner lock state (a database held by a running server fails
  with the holder's pid and the join hint) and the file size. Like any
  `Open`, it moves a pre-Laravel database aside and errors on a file that is
  not a gitlayers database or is newer than known.
- **harness `agy`/`codex`/…** — one line per distinct harness the
  configuration can put on a pass, including second-opinion pairs
  (labeled `second opinion`): `exec.LookPath` plus, when the binary
  answers `--version` within the 5s probe budget, its version string.
  Found on PATH is what the check
  requires: a harness that hangs or errors on `--version` still passes,
  with the version reported as `unknown (no response within 5s)`. A
  missing one fails and names the config file that set it —
  `set in <repo>/.gitlayers/config.toml but not found in PATH` (the
  project file wins over the global one in the wording) — or
  `built-in default` when nobody configured it.
- **server** — `GET http://<addr>/api/health` with a 2s timeout; reports
  running (and the version when the response carries one) or fails with
  the start hint.
- **environment** — `git` on PATH (with its version) and, when
  `~/.gitlayers` exists, its permissions (it holds the review database;
  group/other access fails the check).

### `gitlayers status`

Read-only summary of the **running** server — the same state the web UI
shows, one block per project:

```sh
gitlayers status                    # all projects on 127.0.0.1:55492
gitlayers status -a 127.0.0.1:6000  # another server instance
gitlayers status --json             # raw GET /api/status payload
```

Per project: the registered path and its state (`active`/`stale`/`pinned`),
the branch rows with their last-seen times, the latest pipeline run (state,
created/finished times, error message), and the unresolved comment count.
The first line carries the server address and version. With no server
running, the command fails cleanly with the start hint
(`gitlayers <repo>`).

## Logging

All diagnostics go through one structured logger: Go's `log/slog` with a
JSON handler on stderr. Every line is a JSON object with `time`, `level`
(`DEBUG`/`INFO`/`WARN`/`ERROR`), `msg`, and structured attributes (for
example `"err"`, `"project"`, `"branch"`), so lines can be grepped or
shipped as-is:

```json
{"time":"2026-09-26T12:00:00+03:00","level":"INFO","msg":"swept /repos/demo gone: 1 runs, 1 sessions, 1 comments kept"}
{"time":"2026-09-26T12:00:01+03:00","level":"WARN","msg":"shutdown proceeding with pipeline goroutines still finishing"}
```

Verbosity: `--log-level debug|info|warn|error` (valid on every
subcommand), falling back to the `GITLAYERS_LOG` environment variable; an
explicit flag wins, and the default is `info`.

The server's Laravel application logs through this same handler (framework
entries such as recovered panics carry the request attributes), so there is
one stream and one format. Nothing is written to stdout for logging, which
keeps `gitlayers mcp` stdio output to protocol messages only.

Scope: the server's diagnostics (boot repairs such as orphan-run recovery,
branch sweep and run retention; store write failures; panic recovery)
log through slog. The `gitlayers: …` plain-text lines on stderr that
commands print directly — CLI-facing messages like "second signal" — are
user output, not log lines, and stay verbatim. The opt-in pipeline tracer
(`GITLAYERS_PIPELINE_DEBUG=1`, `[pipeline-debug] …` lines) keeps its
plain-text format. Agent-harness CLIs (`agy`, `codex`, `opencode`) and the
layergen pipeline write their own diagnostics and are not part of this
handler.

## Configuration

Two optional TOML files configure gitlayers:

```txt
~/.gitlayers/config.toml          global defaults
<repo>/.gitlayers/config.toml     per-project overrides
```

The files merge field by field: a project value replaces the global one,
and an empty field inherits the global value. The merged config slots into
the precedence chain between flags and environment variables:

```txt
CLI flag > project file > global file > env > built-in default
```

In practice: a flag only applies when you explicitly pass it; a config
value beats the `LAYER_BIN`/`SECURITY_MODEL`/… environment variables;
a missing file is not an error. A malformed file is a hard error naming
the path and line, and unknown keys are rejected (typos fail loudly).
A leading `~` in `[db] path` expands to your home directory.

Default file — the full key reference (`gitlayers init` writes it
verbatim):

```toml
[server]
addr = "127.0.0.1:55492"          # host:port the web UI listens on

[db]
path = "~/.gitlayers/gitlayers-v2.db"  # ~ expands; ":memory:" = ephemeral

# Shared defaults for every pipeline pass (layers, describe, security,
# review).
[harness]
name      = "agy"                    # agy | codex | opencode — claude is not supported
model     = "gemini-3.8-flash-low"   # model id the harness CLI accepts
reasoning = ""                       # low | medium | high — empty = harness default
timeout   = "30m"

# Per-pass overrides. Only name / model may be set here; anything left
# commented inherits from [harness] above. Uncomment to diverge one pass.
[harness.layers]
# name  = "agy"   # agy | codex | opencode — claude is not supported
# model = "gemini-3.8-flash-low"

[harness.describe]
# name  = "agy"   # agy | codex | opencode — claude is not supported
# model = "gemini-3.8-flash-low"

[harness.security]
# name  = "agy"   # agy | codex | opencode — claude is not supported
# model = "gemini-3.8-flash-low"

[harness.review]
# name  = "codex" # agy | codex | opencode — claude is not supported
# model = "gpt-5.6-terra"

# Diagrams run as their own pass (QALAMIO-55); they inherit the shared
# harness and never fail the run.
# [harness.diagrams]
# name  = "agy"
# model = "gemini-3.8-flash-low"

# Any of describe, security, review or diagrams can be switched off. A
# disabled pass never runs and is left out of the pipeline snapshot. Absent
# means enabled; [harness.layers] cannot be disabled.
# [harness.review]
# enabled = false

# for_engineer adds "explain for a new engineer" writing rules to a step.
# Absent means on for layers, describe and diagrams, off for security and
# review.
# [harness.security]
# for_engineer = true

# Corroborating second-opinion models for the security and review passes.
# mode: auto runs a second opinion only when a pass warrants corroboration;
# always forces it on every run. Pairs must be complete or not set at all.
[second_opinion]
mode = "off"                       # auto | always | off

[second_opinion.security]
# name  = "agy"   # agy | codex | opencode — claude is not supported
# model = "gpt-5.6-terra"

[second_opinion.review]
# name  = "agy"   # agy | codex | opencode — claude is not supported
# model = "gpt-5.6-terra"
```

Key reference:

| Key | Applies to | Meaning |
| --- | --- | --- |
| `server.addr` | `gitlayers <repo>`, `mcp`, `findings`, `comments` | Listen/connect address. Empty keeps `127.0.0.1:55492`. A `--addr` flag wins. |
| `db.path` | review store | SQLite file; `~` expands, `:memory:` gives an ephemeral database. The server opens it at startup — `--db` outranks this key; an empty value defers to `GITLAYERS_DB`, then `~/.gitlayers/gitlayers-v2.db`. |
| `harness.name` / `harness.model` | all five pipeline passes | Shared harness + model default. Harness must be one the pipeline can sandbox (`agy`, `codex`, `opencode`); anything else fails closed at launch, exactly like an unsupported flag value. |
| `harness.reasoning` | all five passes | Reasoning effort; empty means the harness default. Validated per harness like `--reasoning`. |
| `harness.timeout` | all five passes | Per-pass bound as a Go duration (`"30m"`). Invalid durations are rejected. |
| `harness.layers` / `harness.describe` / `harness.security` / `harness.review` / `harness.diagrams` | one pass each | Optional per-pass `name` / `model` / `reasoning` overrides of the shared values. A config-set harness shows up in the pass timings, the UI pipeline states, and the generated artifacts. |
| `harness.<step>.for_engineer` | one pass each | `true` / `false`. Whether the step's text is written for a new engineer. Default: on for `layers`, `describe`, `diagrams`; off for `security`, `review`. Hunk explanations follow `describe`. Also the **Explain for a new engineer** checkbox under each step's model in Settings. It is a request to the model and is not checked. |
| `harness.providers.<id>` | provider defaults | `<id>` is `agy`, `opencode`, `codex` or `claude`. Keys: `model` and `reasoning` (the provider's default), then one key per step (`layers`, `describe`, `security`, `review`, `diagrams`) holding that step's model, with its effort in `<step>_reasoning`. Used when a step names that provider (see Model settings). |
| `second_opinion.mode` | corroborating passes | `auto` / `always` / `off` (default `off`), same values as `--second-opinion` / `SECOND_OPINION`. `auto` corroborates only when a pass warrants it; `always` forces every run. |
| `second_opinion.security` / `second_opinion.review` | security / review corroboration | Nested `name` / `model` pairs (same shape as the `harness.<pass>` tables), same pairing rule as the flags: configure both or neither. |

Example — codex for everything, agy only for the fast layering pass:

```toml
[harness]
name  = "codex"
model = "gpt-5.6-terra"

[harness.layers]
name  = "agy"
model = "gemini-3.8-flash-low"
```

### Model settings

Settings opens over the current page from the bottom-left button and adds
`/settings/models`, `/settings/providers` or `/settings/shortcuts` to its URL,
so it can be linked and reloaded, and Back closes it. The model picker lists
each provider's own models and effort levels; only listed models and levels can be chosen. Starred models are remembered in the browser.
While settings is open, provider status and model lists are re-read every 30
seconds, and a provider whose installation changed is asked again at once.

The web settings page (and `GET`/`PUT /api/settings/models`) edits the
global file only. It maps onto the same keys above: `defaultProvider` is
`harness.name`, `defaultModel` is `harness.model`, `defaultEffort` is
`harness.reasoning`; each step is `harness.<step>`; each provider is
`harness.providers.<id>`. Saving rewrites only those managed keys in place,
so comments, other keys and the file mode survive. Invalid input (provider
outside `agy`/`opencode`/`codex`/`claude`, unknown step, values over 200
characters or with control characters) is rejected and the file is left
untouched.

Each pipeline run resolves every pass's provider, model and effort
per field, first non-empty wins:

1. the step's own entry (`harness.<step>`),
2. the provider's step entry (`harness.providers.<id>.<step>`),
3. the provider's default (`harness.providers.<id>.model` / `reasoning`),
4. the global default (`harness.model` / `harness.reasoning`).

The global default applies only when the resolved provider is the default
provider, so one provider's model never reaches another. CLI flags still
win over all of this: `--reasoning` beats any effort, and a `--<pass>-bin`
flag that names a different provider drops the config model and effort
for that pass.

Effort reaches each harness in its own way: agy `--effort`, codex
`model_reasoning_effort`, opencode a `#variant` suffix on the model.
Effort values are checked for the harness when a run starts, not on save.
Pipeline runs read config per run, so a saved change applies to the next
run without restarting the server.

## Multiple Repos

First `gitlayers` process starts HTTP server.

If another `gitlayers` process starts with same `-addr`, it does not start a second server. It registers its repo with existing server through:

```txt
POST /api/projects        {"repoPath": "<abs path>", "generateLayers": true}
```

`generateLayers` is the joining process's `--generate-layers` choice (absent
means on). The join starts layer generation in the background when the
branch has no run yet; see "Automatic generation".

Then it prints a project-scoped URL:

```txt
http://127.0.0.1:55492//project/<project-id>/overview
```

That lets multiple repos be open in same UI server.

Project IDs are MD5 hashes of absolute repo paths.

There is no default project. Every review lives under its own
`/project/<id>/…` route; the bare URL `http://127.0.0.1:55492/` shows the
projects list (`/projects`) with every registered project, its live/waiting
state, review pipeline progress, changed-file and finding counts, and a close
action. The list refreshes progress in the background; unavailable counts show
as dashes rather than zero. A stale pipeline is labeled as an earlier review.
The overview holds its layout with a skeleton and a short progress message
while the change stack loads.

### Project Lifecycle

- Each CLI process (owner and joiners) heartbeats its project every 10s via
  `POST /api/projects/{projectID}/heartbeat`.
- The server expires projects whose last heartbeat is older than 45s
  (dead CLI processes disappear from the list on their own); a scheduled
  sweep checks every 15s (Laravel's scheduler runs the sweep task).
- MCP-owned projects are pinned and never expire (no CLI process backs them).
- `DELETE /api/projects/{projectID}` closes a project from the UI: its
  sessions and comments are deleted from the store and the owning CLI process
  exits on its next heartbeat 404. If the project is a large-PR checkout, its
  worktree, snapshot and bare clone (when last) are also removed.

## Live Mode

The web UI always renders the current review scope (working tree vs `HEAD`, or
the `--base` range when given) as a change stack: an overview page with stat
cards and layer summaries, one page per layer with split diffs, and a security
blast-radius graph.

It calls:

```txt
GET /api/projects/{projectID}/change-stack/overview
GET /api/projects/{projectID}/change-stack/revision
GET /api/projects/{projectID}/change-stack/layers/{layerID}
GET /api/projects/{projectID}/change-stack/files
GET /api/projects/{projectID}/change-stack/files/{path}[?context=N]
```

Behavior:

- the overview loads once per project and stays diff-free (payload size);
  opening a layer fetches all its files, raw hunks and summaries in one
  response, cached by project and layer until the revision changes.
  Session decisions, explanations and questions share one catalog query.
- the files view bulk-loads every file WITH its full diff in one
  `/change-stack/files` request on open — never one request per file; the
  overview uses the single-file endpoint for individual context previews.
  File cards never issue fallback requests.
- the UI polls the revision every 2 seconds; on change it reloads the stack
  and invalidates cached layers and file diffs
- with `--layers-json`, files group into capability layers; without it, the
  whole diff renders as a single "All changes" layer
- files touched by the diff but absent from the layers JSON gather into an
  "Additional changes" layer (titled "All changes" until the layers pass
  lands for the current diff — previous-run grouping never poses as
  leftovers); files listed in the JSON but no longer changed
  are dropped
- working-tree mode also reviews untracked (never `git add`ed) files as new
  files, so agent-written code is reviewable before any commit; binary files,
  gitignored paths, symlinks, files over 1 MiB, and more than 500 untracked
  files are skipped
- browser-only state (viewed files, sidebar, drafts) is in memory per tab —
  refreshing the page resets it

## Review Delivery Adapters

Submitted reviews always land in the server's SQLite store — the
local adapter that `gitlayers comments` and the MCP agent read. Additional
delivery targets plug in through the `ReviewSink` interface
(`internal/server/review_sink.go`): `GitHubReviewSink` is the reserved seam
for posting comments directly onto a GitHub pull request; until implemented
it reports a clear error instead of dropping reviews, and sink failures never
fail the reviewer's submit.

## Review Findings

With `--findings-json`, pipeline findings render as reviewer-bot comments,
visually distinct from human comments. Each finding leads with its location
and severity hierarchy: severity word (critical red, major orange, minor
yellow, trivial gray), kind chip (Correctness, Performance, Security,
Simplification), and file and line ("entire file" for file-level findings),
followed by the title and a concise clamped explanation. The full detail
(including suggested changes), verification, supporting labels, and the
finding id sit behind a Details toggle, so the default list stays scannable.
When the parsed diff contains the reported line, the card shows a short
code-context snippet around it (deleted rows show their old-file content);
file-level, collapsed, or out-of-diff findings get no snippet — context is
never fabricated. Optional simplifications render as separate blue advice
cards ("Informational", sorted after defects) so advice never reads as a
confirmed defect. All controls are keyboard-reachable buttons with visible
focus and meaningful labels.

Findings are navigable by file and line: the overview Summary card groups
findings by file with counts, and each finding's location button jumps to
the files view at that exact line — the canvas centers and flashes the row
with the finding rendered beneath it, and browser back returns to the
overview. Findings whose line is context, collapsed, or truncated render
inline where the diff allows or at the file card header. File headers show
a findings-count chip.

With layers data, each file card also offers a `Summaries N` toggle: the
describe pass's per-hunk change digests, each with its new-file line range,
line count, and attention severity (high red, medium orange, low gray).
Severity pills filter the list; the eye tracks seen state per summary
(tab-local, with a progress count and reset); the chevron collapses
individual cards or all at once; the arrow jumps the diff to the range and
the Comment button opens a composer pre-anchored to it. The layer and files
views also mount a right-hand Summaries rail with Summaries / Comments tabs:
per-file summary groups with the same seen toggles, severity filter, and
progress counter (shared with the inline lists), plus a comments list that
jumps to the file each comment anchors to. The rail scroll-syncs with the
diff: scrolling the file cards pins the matching per-file section in the
rail, and clicking a section header smooth-scrolls the diff to that file's
card (no route change — line-level jumps via the arrow/Comment stay as
they are). The overview "What
changed" prefers the pass's two-sentence domain-language summary (closed
with the file/layer scope) over the mechanical layer-title enumeration,
and "Why it matters" names review findings plus security concerns.

While the review pass is still running, the findings card says the review is
being generated (harness · model · elapsed); on failure it shows the error
with a Retry button.

Without a findings JSON and with no pipeline running, the findings card
offers to start generation.

## Pipeline Generation States

Each pipeline pass reports `pending` → `running` → `done`/`failed` (plus
`idle` before the first run), with harness, model, attempt count, and
duration. The UI follows the status over the SSE stream while a run is
active (2-second polling otherwise — see "Pipeline status stream" below):

- the sidebar Generation card lists all five passes with live timings and
  per-pass Retry buttons on failure
- pages whose artifact is missing show a generating banner naming the
  harness, model, and elapsed time (layers → layer list, describe →
  summaries, diagrams → diagrams, review → findings,
  security → blast radius and security review)
- failed passes show the error with a Retry button; retrying a named pass
  re-runs only that pass against the run's snapshot — even while a
  different pass is still running (only the target itself being live
  answers 409). An empty retry resumes the whole tail and still needs
  every pass idle
- after a restart a named retry rebuilds the project's latest stored run
  from its persisted snapshot (`<repo>/.git/gitlayers/state.json` plus
  `runs/<runID>/`) and re-runs only that pass; the other passes keep their
  stored results and no new run row is created. A stored run that cannot
  be rebuilt (missing or mismatched state, corrupt snapshot, or a latest run
  that was an empty-scope skip) answers `409` and nothing runs. Only a
  project with no run at all, or a retry with no pass or `layers`, starts a
  new run. Passes that were `running` when the process died come back
  `failed` so they can be retried.
- retrying `layers` when the review is stale and nothing is running (**Review
  latest changes** / **Regenerate review**) starts a new run on the current
  code with the current Generation settings, so newly enabled steps run too
- the Diagrams step draws two kinds of diagram from one prompt: sequence
  diagrams and, when a layer changes what a person sees, up to 3 low-fi
  **screens** (usually one). Both are optional: a layer gets them only when a
  picture helps. Each screen says in a sentence what is new and highlights it;
  an arrow appears only for an action with a result worth seeing, never for
  navigation, and runs from the button that triggers it. Hovering a label shows its `file:line`; a label not found in the
  layer's files is red, and example values are italic. The layout is
  approximate.
- each sequence diagram has a note saying what behaves differently now, and
  starts changed steps with "Now"
- every prompt asks for plain writing (short sentences, everyday words, the
  project's own terms, a Flesch reading ease of 65 or higher). Each layer also
  gets a past-tense description and a separate **check**: one thing in it that
  could break. The check shows under the description with a warning icon, on
  the layer page and in swipe review. Layers generated before this have none.
  Steps with **Explain for a new engineer** on
  also ask for the product's own names and for every change to be covered. This is a
  request to the model; the answer is not scored or rejected on it. The
  button's draw also sends the start of the repository's README for context
- a layer's **Diagrams** tab has **Generate diagram for this layer** (or
  **Redraw this layer**). It asks the Diagrams step's tool about that layer's
  diff only, without rerunning other steps or other layers, even when the
  Diagrams step is switched off. A layer with no handoff to draw keeps what it
  had and says so. A later run of the Diagrams or a review step replaces these.
  The request answers `409` while a review is running or before any review has
  run, and `413` when the layer's diff is over 300 KiB. It forks the run's
  Layering session when the tool advertises ACP fork and Layering ran with the
  same tool, model and effort as Diagrams (the finished run's directory is
  recreated empty for the call, then removed); otherwise a fresh session runs.
  The request has no server time limit; the AI answer is limited to 10 minutes.
  A started draw keeps running if you leave or reload the page, and the button
  still reads **Drawing this layer…** when you return. A second `POST` for the
  same layer meanwhile answers `409`, and
  `GET .../change-stack/layers/{id}/diagrams` answers
  `{"drawing": bool, "count"?: n, "error"?: "…"}` for the latest draw. This
  state is held in memory, so a server restart stops the draw and forgets it
- layer contents are passed by file reference to tools that can read staged
  files (claude, agy): the prompt carries paths, never the diff. Codex and
  opencode cannot read them, so their prompts carry the records inline
- the CLI prints the same per-pass timings after `gitlayers layers`

API (default and project-scoped forms):

```txt
GET  /api/projects/{projectID}/change-stack/pipeline
GET  /api/projects/{projectID}/change-stack/pipeline/log?pass=<name>
GET  /api/projects/{projectID}/change-stack/pipeline/inputs?pass=<name>
GET  /api/projects/{projectID}/change-stack/pipeline/stream   (Server-Sent Events)
POST /api/projects/{projectID}/change-stack/pipeline/retry
POST /api/projects/{projectID}/change-stack/pipeline/stop
```

### Batches, Continue and Retry

Security analysis and code review send the change in batches, two calls at a
time. A batch is up to 384 KiB, up to 1024 KiB when the harness reports a
context window of 500k tokens or more. Each batch is saved when it finishes
and its findings appear immediately. A pass with a failed batch is `failed`.
`POST .../pipeline/retry` takes `{"pass": "review", "mode": "continue"}` to
run only the batches without a successful result, or `"retry"` (the default)
to discard them and run all. The pass list shows saved batches, such as `3/8`.
Every model step runs its calls through the same batch runner, which saves
each batch under a key of its prompt, harness and model. A changed prompt,
model or harness is a new batch, never a reused one.

- **Security and code review** send one call per packed group of layers, up
  to the window-sized budget. Several small layers share a call. Findings
  from each finished batch are published at once, with IDs derived from the
  finding's identity, so a re-publish updates rather than duplicates.
- **Diagrams** send one call per layer part (agy: one call for all parts).
- **Summaries (describe)** and **layering** are effectively single-batch: the
  summaries merge against one grouping and overview, and the grouping is a
  partition of the whole change, so neither can be split without losing that.
  They still save their answer, so Continue reuses it.
- **Dependency check (deps)** makes no model call and has no batches.

A pass with some failed batches is `failed`, with the answered batches kept
and counted (`batchesDone`/`batchesTotal` per pass in the snapshot). Continue
is offered for it. Automatic recovery from a stalled pass continues rather
than discards.

### Dependency check

The `deps` step reads changed lockfiles in Go, with no model call, and reports
unusual package sources, plain HTTP, checksum changes at an unchanged
version, newly recorded install scripts and major downgrades. It is part of the
security review: it runs only while the security step is on. Switch it off on
its own in Settings (under Security), or with `enabled = false` under
`[harness.deps]`. Lockfile contents
are not sent to any model step.

### Pass lifecycle (state machine)

Every pass of a run also has an explicit lifecycle, persisted per run in
`pipeline_pass_states`. Each snapshot pass and each SSE
pass event carries it next to the unchanged `status`:

```txt
not_started → starting → completed
                       ↘ failed
failed | completed → starting     (a retry re-enters the attempt)
```

- `state` is one of `not_started`, `starting`, `completed`, `failed`.
  `status` keeps its values (`pending`, `running`, `done`, `failed`), so the
  existing UI and MCP clients keep working. Read `state` for the lifecycle.
- Entry timestamps: `notStartedAt`, `startingAt`, `completedAt`, `failedAt`.
  `lastProgressHeartbeatAt` is refreshed every 2s while a pass is
  `starting`. Timestamps are RFC 3339 in JSON. `stalled` (boolean, always
  present) is true while a `starting` pass's heartbeat is older than 15s.
- Illegal edges are rejected in the store (`ErrInvalidTransition`), and the
  row is left as it was. A failed pass records `failureReason`:
  `error`, `cancelled` (the user stopped the run) or `stalled`.
- **Retry responses**: `POST .../pipeline/retry` reserves the pass it will
  run before it answers `202`, so `state` is already `starting` in the
  response's follow-up snapshot. That covers a named pass (its own pass),
  an empty retry that resumes the tail (the first unfinished pass), and a
  fresh Generate (layers). The reservation is ended by the run: a pass that
  never got to start is failed with the reason the run ended. While the run
  is live, that reserved pass and `overall` also read `running`, so the UI
  shows loading from the first response instead of the previous outcome.
- **Stalls**: a `starting` pass whose heartbeat is older than 15s has no
  live owner. The snapshot marks it `stalled: true` on its pass entry while
  that holds. A watchdog (every 2s, also running right after boot) fails a
  stalled pass with `failureReason: stalled`. The stalled pass is then
  retried **once, automatically, on its own**: the run's pipeline is
  rebuilt from storage when no process holds it, and only that pass
  re-runs. The once-only claim is stored per run and pass, so a second stall
  of the same pass, including after another restart, stays failed with a
  message saying it was not retried automatically. A pass the user stopped
  is never retried automatically, and a run that is no longer the project's
  latest is not retried.
- **Shutdown** (SIGTERM): a pass interrupted by shutdown is not recorded as
  an ordinary failure. Its row stays `starting` with no heartbeat, so the
  stall path above recovers it after the next boot.

### Automatic generation (open and join)

Layer generation starts by itself when a review is opened or joined; nobody
has to press Generate. The starts run in the background and never delay the
open response:

- `POST /api/pulls/open` (after the snapshot is stored) and the large-PR
  job (after its checkout finishes),
- `POST /api/projects` (a local repo registering or joining the server),
- the owning CLI process at boot (`gitlayers <repo>`).

An automatic start happens only when the **branch has no run at all**. Any
earlier run stands: completed, in flight, failed, cancelled, or stale because
the diff changed since. A failed, cancelled, or stale run is never regenerated
automatically; the user regenerates explicitly. An empty review scope starts
nothing and records nothing. Automatic generation is off unless the server
was started with it (the CLI sets it from `--generate-layers`, default on).

A joining process sends its own `generateLayers` choice with
`POST /api/projects` (absent means on). With `false`, that join starts
nothing.

### Pass logs (CI-style)

Every harness invocation's stdout — primary run, retry attempts, and
corroborating second opinions — is captured per pass and stored in the
database (`pipeline_pass_logs`, keyed by run + pass, tail-capped at 1 MiB,
deleted with the run by retention). `GET .../pipeline/log?pass=<layers|describe|security|review|diagrams>`
returns `{pass, runId, state, log, truncated}` for the newest run; a pass
that has not logged yet returns an empty `log` with 200. The UI surfaces
this on the **Pipeline page** (sidebar → Pipeline): pass list on the left,
the selected pass's agent output on the right, tail-following while the
pass runs. Pass titles in the sidebar generation card link to the same
page.

Harness stdout streams live: the subprocess adapter feeds raw stdout
through a coalescing sink (at most one captured chunk per 200ms), so the
log — and each SSE `log` frame — grows while the harness runs instead of
landing in one batch at exit. Each invocation opens with a
`[harness <bin> · model <model>]` header line, and a failed invocation
appends a `[harness error] …` tail (stderr first, stdout fallback,
secret-redacted — also on the cancel path, so a stopped pass carries its
last output).

**Stop**: `POST .../change-stack/pipeline/stop` gracefully stops the
project's live run or lone-pass retry (`202 {"status":"stopping"}`;
`409` when nothing is in flight). With an empty body every in-flight pass
stops. With `{"pass": "<name>"}` only that pass stops: its harness process
group receives SIGTERM (SIGKILL after a 3s grace), while passes running
beside it continue and keep their results. `409` when that pass is not
running, `400` for an unknown name. A pass the user stopped records
`failureReason: cancelled` and is never retried automatically. A stopped
pass fails the run's final state, so the run lands errored; the stopped
pass and the run are retryable like any other failure. The Pipeline page
shows a Stop button above the output box while a pass runs.

### Disabled steps

`describe`, `security`, `review` and `diagrams` can be switched off with
`enabled = false` in their `[harness.<step>]` table (absent means enabled;
`layers` cannot be disabled and is rejected at load). The web settings
carry it as `steps.<step>.disabled` (`GET`/`PUT /api/settings/models`,
default `false`). Behavior:

- a disabled pass never runs: not in a fresh run, a resumed tail, a retry,
  an automatic retry, or an automatic start. Its harness is never invoked.
- it is omitted from the pipeline snapshot's `passes`, and `overall` is
  `done` once the enabled passes are done. Results stored before the step
  was disabled are not shown.
- `POST .../pipeline/retry` for a disabled pass answers `409` and starts
  nothing.
- the change applies to the next run without a restart. CLI
  `--<pass>-bin` flags do not re-enable a disabled pass.

### Input inspector (per-invocation)

While the log shows what the harness *printed*, the input inspector
captures what it *received* (QALAMIO-65): at every harness invocation's
start — primary run, retry attempt, corroborating second opinion — the
pipeline reports the full rendered prompt, the resolved command line
(harness binary + argv + working directory; empty for test fakes), and
every staged payload file with its content (size, truncated flag when a
payload was capped at 512 KiB). Capture is written straight to the
database (`pipeline_pass_inputs` + `pipeline_pass_input_files`, content
deduped per run by sha256 in `pipeline_input_blobs`; all deleted with the
run by retention) and is immutable once written, so inputs are queryable
while the pass still runs.
`GET .../pipeline/inputs?pass=<layers|describe|security|review|diagrams>`
returns `{pass, runId, state, invocations}` for the newest run, each
invocation `{invocation, bin, args, dir, prompt, files}`; a pass with no
captured invocation answers an empty list with 200. No SSE frames — the UI
fetches when the section expands and re-polls while the pass runs. The
**Pipeline page** renders this as an Inputs collapsible above the stdout
pane, collapsed by default with a file-count + size summary; each
invocation lists the prompt, one block per payload file (name, size,
truncated badge), and the command line, every block with a copy button.

### Pipeline status stream (SSE)

`GET .../change-stack/pipeline/stream` pushes pipeline transitions while a
run is active. The response is `text/event-stream`; an unknown project
answers `404` before any stream byte. The server closes the stream right
after the terminal event, and a client that sees a non-active snapshot
(`idle`) closes its side — the stream never idles a run that does not
exist.

Pass events on the stream (and every pass in the snapshot) carry the
lifecycle fields described under "Pass lifecycle (state machine)": `state`,
`notStartedAt`, `startingAt`, `completedAt`, `failedAt`, and
`lastProgressHeartbeatAt`. A pass event is sent when a pass finishes (done or
failed); a starting pass shows up in the next snapshot, as `state: starting`.

Event frames carry a monotonic `id`:

- `event: snapshot` — the full status object `GET .../pipeline` returns
  (`overall`, `passes`, `updatedAt`, `diffHash`, `runId`, `stale`). Always
  the first event of a connection.
- `event: pass` — one pass changed, emitted by the pipeline adapter's pass
  hook at completion (`pass` is the pass's full state, `overall` the new
  overall state). Pass *start* is visible in the snapshot; pass events
  fire when a pass lands (`done`/`failed`).
- `event: log` — a pass's captured log grew: `{"pass": "<pass>", "log":
  "<full log so far>"}`. Full frames, not deltas — a client that joined
  mid-pass cannot lose a chunk. The pass-log endpoint stays the source of
  truth (`truncated` and run metadata); 2-second polling continues only
  while the stream is closed.
- `event: done` — terminal, then the server closes the stream:
  `{"status": "successful"|"errored"|"ready", "snapshot": {...}}`. A
  `ready` done marks an empty-diff skip (no pass ran). Per-pass timings
  ride the snapshot; per-pass error strings ride each pass record.

Heartbeats are `: ping` comment lines every 15 seconds, and every write
pushes the connection's write deadline forward (~75s), so a stream
outlives the HTTP server's 60s `WriteTimeout` — other routes keep theirs.

Reconnect: an `EventSource` resends its `Last-Event-ID` automatically. The
server then replays every pass the run row's persisted passes JSON records
as finished — flagged `isReplay: true` — followed by a fresh `snapshot`.
The snapshot alone re-baselines exact state (the set a client already saw
is not tracked anywhere — no extra table), so no transition can be missed
whether the client merges only pass deltas or replaces state on snapshots.

The web UI opens the stream while the polled snapshot reports an active
run (`running`/`pending`), applies `pass` events incrementally, flips
terminal on `done`, and closes the source. On any stream error it falls
back to the existing 2-second polling path (which also remains the
fallback for agents and non-JS clients); the next active run opens a
fresh stream. While the stream is live the 2s poll pauses — the Network
tab shows one long-running stream instead of poll spikes.

`GET` returns `{ overall, passes: [{ name, title, status, harness, model,
attempt, startedAt, finishedAt, durationMs, error }], updatedAt, diffHash,
runId, stale }`. `diffHash` fingerprints the diff the run was generated
from and `runId` names the immutable snapshot a retry reuses; `stale` is
`true` when the live diff no longer matches the hash (omitted when the
snapshot carries no diffHash). `POST` accepts
`{ "pass": "layers"|"describe"|"security"|"review"|"" }` (empty resumes from the first
unfinished pass, or starts the pipeline when idle) and returns `202`; a
second run while one is in flight returns `409`. Retry re-runs the failed
tail against the run's persisted snapshot — it never re-renders the
working tree; starting a new run is the refresh path. Persisted states
recorded before the describe split (three passes) gain a pending describe
row on read; their stored overall is left untouched.

### Persisted state and provenance

After every state transition the pipeline writes its state machine to the
repo's git storage via `git rev-parse --git-path` — `<repo>/.git/
gitlayers/state.json` for a plain checkout, the per-worktree path for
linked worktrees (best effort — persistence never fails a run, and repos
without usable git storage skip it). Inside git storage the file is
invisible to git status, so it can never join the repo's own diff.

- the state survives server restarts: with no live run, the pipeline endpoint
  serves the newest recorded pipeline run row (per-pass statuses,
  harness/model, timings, diff hash); repos with no recorded runs fall back
  to the persisted state machine —
- stale detection: when the recorded diff hash differs from the live diff,
  `GET` sets `stale: true` and the UI labels served artifacts as "from a
  previous run" (generation card note plus per-page banners with a
  Regenerate action) instead of presenting stale layers as current
- states recorded before provenance existed (no `diffHash`) omit `stale`
  rather than guessing
- each generated artifact (layers, security, review, findings) is recorded
  with its path and diff hash in the same state file

## Layer Diff Parts

Layer files in the layer payloads carry `hunks: [{ newStart, newEnd }]` —
the changed hunks of each file in new-file line numbers (a deletion-only
hunk collapses to the insertion point). These are derived deterministically
from the diff's `@@` headers by the server, never requested from the model:
the layering pass decides grouping only, so no tokens are spent copying line
numbers and the ranges are always exact.

## Security Blast Radius

`/project/<id>/blast-radius` maps changed components alongside upstream
dependencies, downstream consumers, and potentially impacted files. It keeps
security findings next to the graph so a finding can be traced to its path.

Behavior:

- Use search and kind filters to narrow the graph. The layout orders
  upstream → changed → downstream → impacted. Relationship labels and
  evidence live in the inspector to keep links readable.
- On a phone the list opens first. Use Map, Findings and Details to switch
  context. Selecting a finding focuses its related path.
- clicking a card opens the inspector (why it matters, lines / dependents /
  impact score, linked findings, evidence paths with copy, in/out
  relationships, `Open in layer`); clicking an arrow inspects the
  relationship kind, label, badge, confidence, and detail
- `Esc` clears node / edge / finding selection
- empty graphs render `No material blast radius` with the
  `gitlayers layers <repo>` command; graphs without concerns render
  `Changed code structure` but keep the impact map
- blast nodes carry optional `filePath`, `layerId`, and `why`; edges carry
  optional `confidence` and `detail`. The server backfills `layerId` /
  `filePath` / `why` from the live layers when the findings JSON omits them,
  and defaults missing edge kinds to `changed`, so old findings files keep
  rendering.

API:

```txt
GET /api/projects/{projectID}/change-stack/blast
```

Returns `{ stats, nodes, edges, securityConcerns }` from the same stack the
overview serves.

## Sessions Mode

Sessions mode creates snapshot reviews.

Supported diff types:

- `working`: working tree vs `HEAD`
- `staged`: staged changes
- `refs`: base ref plus optional head ref; the base alone may be a range such
  as `main...HEAD` (merge-base diff)

Create session through UI or API:

```txt
POST /api/projects/{projectID}/sessions
```

Example request:

```json
{
  "mode": "refs",
  "baseRef": "main",
  "headRef": "feature-branch"
}
```

Session diffs are snapshots. The browser uses `POST /api/projects/{projectID}/sessions`
with `{"mode":"stack"}` to match the active working-tree or `--base`
comparison. **Review latest** (a small button on the title row) starts a fresh snapshot when the diff
changes. Decisions carry forward only for identical hunk IDs in the latest
matching project, branch and comparison. Comments stay on their original review.

### Reviewing a layer

Layers show product additions/deletions separately from test lines. Product
counts exclude test lines. Expand the layer description for the intended
outcome and follow a human-review link to inspect sensitive changes. The
Hunks rail follows the active code and supports questions for the agent.
A hunk you choose stays selected until you scroll the code yourself, and jumps
scroll smoothly unless reduced motion is on.
A hunk without a summary has an **Explain** button. It asks for a one-sentence
explanation on the Summaries session and shows it on that hunk's card.
The question box sits under the rail for the selected hunk; each question and
its answer show on that hunk's card.
In Diagrams, select a numbered step to highlight sender and recipient, zoom
or fit the drawing, or use **Read as steps** for a phone-friendly transcript.

**Swipe review** opens one layer at a time. Pan code to read long lines,
then swipe on the bottom strip or press the cross (request changes) or check
(approve). Use `R`, `A`, or `S` to request changes, approve or skip. A
left swipe, cross or `R` prompts for a comment before saving. You can also
reject without a comment. Back and Next (left/right arrows) browse earlier
hunks without changing decisions. Resume review returns to your place;
Back also works from the summary. Undo restores the prior
decision. Exit at the top; Continue review returns to undecided hunks.
At the end you can start the next layer. Decisions alone do not submit feedback.

Each hunk shows about eight surrounding context lines on each side, dimmed so
the card's own lines and hunk stand out; neighbouring hunks' changes stay
dimmed. The wider context comes from the single-file endpoint with
`?context=24` and falls back to the card's original hunk if the fetch fails or
the line numbers moved. Hunk decisions still match the original card header.

The AI explanation sits in a compact fixed-height bar directly under the code:
one clamped line with a **Needs human review** marker and risk count when
present. Tap the bar to open a scrollable floating panel over the code with
the full explanation, checks, risks and the question thread. It does not
reflow the layout and closes on Escape, an outside tap or a card change; focus
moves into the panel and back to the bar.

Line comments work on the swipe canvas too: tap a changed line or drag across a
range to open the composer under that line. Saved comments render inline under
their lines (never duplicated) with Resolve / Send to agent actions, and every
diff view paints a small count badge at the start of the gutter for lines that
already carry comments. Escape closes an open composer before closing the
explanation panel or exiting the dialog, and keyboard shortcuts never fire
while typing in a field. The footer Comment button and reject-with-comment
flow remain available.

## Diff Rendering

Diffs render on a virtualized `<canvas>` — one per file card — inside the
files view and layer files view. There is no DOM row renderer anymore.

- only the visible rows are painted; the scroll height accounts for row
  positions and inline discussions. Extremely tall diffs use scaled offsets.
- each row shows old + new line numbers and a `+` / `−` / space marker;
  additions and deletions are tinted. Long lines wrap onto the next line, so
  a diff never scrolls sideways. Subtle semibold text calls attention to possible state writes,
  credentials, security checks and outgoing data. These are heuristic cues.
- a small lavender count badge at the left edge of the gutter on every
  commented line shows how many comments sit there (unified and split); the
  left gutter padding reserves space so line numbers stay uncovered. Swipe
  review dims rows outside the card's own hunk via an optional row-key set.
- **side-by-side (split) layout** (QALAMIO-51): the Unified/Split toggle in
  the layer files toolbar (and above the Files page list) switches the
  canvas to two code columns that split the card exactly 50/50 (divider at
  the midpoint) — old left, new right, each side with its own line-number
  gutter and code budget recomputed on every resize. Deleted lines pair
  with their added counterparts (empty filler where one side has no line);
  context pairs 1:1; collapsed bars span the full width. Split columns each
  use half the available width and wrap long lines. On desktop, the panel
  button beside the project name collapses or expands both sidebars.
  Comments anchor identically in
  both modes: the right column comments on the new-side line, the left
  column on the deleted line. The choice persists across reloads
  (sessionStorage)
- unchanged runs longer than 8 lines collapse behind an "N unmodified
  lines" bar; there is no per-file row cap
- syntax highlighting paints gpu-lexer token colors onto the canvas. The
  whole old/new file text is rebuilt from the diff and parsed with
  `gpu-lexer` (WebGPU, in-browser — no code leaves the machine) while the
  rows already paint in plain monospace; the colored runs swap in when the
  parse resolves. Added lines highlight from new-file text, deleted lines
  from old-file text. Every span slice is verified against its row text —
  any mismatch falls back to the regex tokenizer, which is also the path
  when WebGPU is unavailable
- clicks and interactions live in a DOM overlay above the canvas:
  transparent per-row hit targets carry the `data-kbd-*` attributes (click
  flows), and comments, findings and the comment composer are pinned under
  their anchor rows
- the keyboard cursor and `Shift` selection are stored in row-model state
  and painted onto the canvas, so a range keeps its tint on every row —
  including rows scrolled out of the painted window or inside other files
  between anchor and cursor
- a dev-only fixture renders a synthetic 50k-line diff without a server:
  add `?bigdiff` (or `?bigdiff=<rows>`) to the hash of the files view, e.g.
  `/project/<projectID>/files?bigdiff`
- **"Should be git ignored" alert layer**: files that match the repo's own
  ignore rules despite being tracked (exact, via `git check-ignore
  --no-index`), well-known generated-artifact patterns heuristically
  (`.playwright-mcp/`, `dist/`, `*.log`, `.env`, …), or paths the layering
  pass flags as generated/local-only (`gitignored` array in
  `layers-output.json`), are pulled out of their layers into one trailing
  alert layer. It only exists when at least one such file is in the diff;
  heuristic-only and AI-only matches carry a `maybeIgnored` flag (exact
  repo-rule matches do not). Uncovered diff files also merge into the layering data's own "Additional
  changes" layer instead of creating a same-titled duplicate
- highlighting is approximate token coloring; it is not language-server
  semantic highlighting
- a minimap on the right edge of the layer page tracks position and marks
  changed regions

## Web UI Routes

Hash routes carry the project ID so a review URL is shareable:

```txt
/projects                                       (projects list — the bare URL)
/project/<projectID>/overview
/project/<projectID>/blast-radius
/project/<projectID>/layers/<n>                 (files view, all files)
/project/<projectID>/layers/<n>?view=diagrams   (sequence diagrams)
/project/<projectID>/layers/<n>?view=files&file=<path>   (file tree + one diff)
/project/<projectID>/files[?file=<path>]        (flat all-files view — every changed file across layers, layer-independent)
/project/<projectID>/comments                   (all reviewer comments + submit review)
/project/<projectID>/history                    (submitted review history, in the review database)
```

There is no default project. Project-less review URLs (`#/overview`,
`#/layers/1`) exist only in static demo preview without a server; with a
server they redirect to `/projects`. The projects list is also where a
project can be closed (deregistered) — its sessions and comments are deleted
from the store and the owning CLI process exits on its next heartbeat. If the
project behind an open tab is closed or expires, the UI bounces to
`/projects`.

## Keyboard Navigation

- `Cmd+K` / `Ctrl+K` — open the search modal (layers, files, findings)
- `Enter` — jump to the selected search result
- `Escape` — close the search modal or comment composer
- `Cmd+Enter` / `Ctrl+Enter` — save the comment in the composer
- Hold `Cmd` or `Ctrl` alone for one second — open the searchable shortcut
  sheet (also under the sidebar menu's "Keyboard shortcuts"). Any other key or
  a click during the hold makes it a chord and opens nothing. The sheet stays
  open after release until `Escape` or a click outside.

Desktop buttons with a real shortcut show a trailing key hint. Hints are hidden
below 768px, where there is no hardware keyboard. Layer swipe review uses `A`
approve, `R` request changes, `S` skip, and `←` / `→` to move between hunks.

In the files view, vim-style movement over diff rows:

- `j` / `k` or `↓` / `↑` — move the cursor down / up one diff row (collapsed
  bars are skipped; the cursor crosses file boundaries in display order)
- `Shift` + a movement — extend a selection range from the anchor row; every
  row in the range is tinted, including rows outside the painted window or
  in other files between anchor and cursor (the selection lives in row-model
  state, so scrolling never drops a tint)
- `c` or `Enter` — open the comment composer on the cursor row (or the whole
  selected range, when one is selected)
- `h` / `l` — collapse / expand the file card the cursor is on
- `Escape` — clear the selection (the cursor stays)

## Selecting Lines

Click any added or deleted line to open the comment composer anchored to that
line — or move the keyboard cursor and press `c`. The comment icon in a file
header opens a file-level composer. Added lines anchor to new-file line
numbers, deletions to old-file numbers.

## Comments

Lines can receive comments through the inline composer.

Comment behavior:

- clicking an added/deleted line opens the composer under that line
- the comment icon in the file header opens a file-level composer
- `Cmd+Enter` on macOS saves, `Ctrl+Enter` elsewhere
- `Escape` closes the composer without saving
- comments can be resolved from the diff (`Resolve` on the comment block) or
  by the AI agent; resolved comments show a green `Resolved ✓` badge
- comments stay private until the reviewer sends them: `Send to agent` on a
  comment block, or select several in "Your comments" and use
  `Send selected (n)` — the server stamps each comment with `sentAt` and
  publishes one `feedback_sent` event for the batch; sent comments show a
  blue `Sent to agent ✓` badge until resolved
- after the agent applies a sent comment it records a note and optional
  test evidence via `mark_feedback_applied`, rendered as
  `Applied by agent: <note>` plus the test evidence under the comment (both
  comment lists and the diff blocks poll every 2s, so out-of-band agent actions
  appear without a reload). The comment enters `verification: "pending"`; the
  reviewer can verify it (`verified`, keeping it resolved) or reopen it
  (`reopened`, unresolved again and back in the agent's `get_feedback` queue
  with the previous note/evidence and reviewer note for context)
- the header shows the unresolved count for the active review
- when the session's output is stale — the live diff changed since the
  review, or a newer review started for the project — an orange `Stale`
  badge with the reason on hover shows in the header and at the top of the
  comments page; the verdict comes from the same server-side staleness
  computation (`feedback/pending`) the MCP agent sees, so UI and agent
  never disagree. Stale is honest labeling, not deletion: comments stay
  readable and resolved stays resolved.

API:

```txt
POST   /api/projects/{projectID}/sessions/{id}/feedback
DELETE /api/projects/{projectID}/sessions/{id}/feedback/{feedbackID}
PATCH  /api/projects/{projectID}/sessions/{id}/feedback/{feedbackID}/resolve
GET    /api/projects/{projectID}/sessions/{id}/agent-payload
POST   /api/projects/{projectID}/sessions/{id}/feedback/send-to-agent      {commentIds: []}
GET    /api/projects/{projectID}/sessions/{id}/feedback/pending
POST   /api/projects/{projectID}/sessions/{id}/feedback/{feedbackID}/applied  {note, testEvidence?}
GET    /api/projects/{projectID}/sessions/{id}/feedback/applied
POST   /api/projects/{projectID}/sessions/{id}/feedback/{feedbackID}/verify   {status: "verified"|"reopened", note?}
```

Agent payload includes comment ID and resolved status:

```json
{
  "comments": [
    {
      "id": "abc123",
      "filePath": "main.go",
      "startLine": 1,
      "endLine": 2,
      "body": "Rename this for clarity.",
      "createdAt": "2026-05-15T...",
      "resolved": false,
      "resolvedAt": null
    }
  ]
}
```

The `id` field lets agents call `resolve_feedback` after processing each comment.

Feedback wire fields now also include optional `appliedAt`, `appliedNote`,
`testEvidence`, `verification` (`pending`/`verified`/`reopened`),
`verificationNote`, and `verifiedAt`. `GET .../feedback/applied` returns each
applied event with `testEvidence` and the comment's current verification
fields. `GET .../feedback/pending` (the agent queue) also returns a reopened
comment's previous `appliedNote`, `testEvidence`, and `verificationNote`.

## Review Canvas (Incremental Hunk Review)

Hunk-by-hunk review for large diffs and phone use. A session's stored diff is
split deterministically into hunks; each hunk carries a stable content-addressed
`id` (16 hex chars of sha256 over file path, hunk header, and hunk lines), so an
unchanged hunk keeps its decision while an edited hunk becomes a new hunk.
Decisions, questions, answers, feedback evidence, and verification are stored
in SQLite and survive browser exits and server restarts. The full wire contract
lives in [REVIEW-API.md](./REVIEW-API.md).

**UI behavior.** The layer view shows a collapsible explanation (layer
description + a "Needs human review" list of the questions a person has to
decide, linked to their diff ranges). `Swipe review` advances one hunk at a time with an
always-visible exit, reject/approve decisions, an optional comment, undo, and
persistent progress resumed from the session's stored hunks; "Needs review"
starts with attention-flagged hunks. Each hunk can open a question thread whose
answers arrive from the agent on the 2s hunks poll. Feedback blocks render
`Applied by agent: <note>` with separate test evidence and a reviewer
Verify / Reopen control (with optional verification note).

**Human-only rule.** Hunk decisions and verification are made only through the
web UI HTTP endpoints below. `get_review_progress` is a read-only MCP view; it
cannot set a hunk decision, resolve a hunk, or verify/reopen feedback. Agents
answer questions and report applied changes + test evidence through the
existing MCP tools.

API:

```txt
GET    /api/projects/{projectID}/sessions/{id}/hunks
GET    /api/projects/{projectID}/sessions/{id}/progress
PUT    /api/projects/{projectID}/sessions/{id}/hunks/{hunkID}/decision   {decision: "approve"|"reject", comment?}
DELETE /api/projects/{projectID}/sessions/{id}/hunks/{hunkID}/decision
POST   /api/projects/{projectID}/sessions/{id}/hunks/{hunkID}/questions  {question}
```

- `hunks` returns `{ sessionId, diffHash, progress, hunks }`. Each hunk has
  `id`, `filePath`, `header`, old/new start/line counts, `startLine`/`endLine`
  (new-side anchor; deletion-only hunks collapse to the insertion point),
  `added`/`deleted`, layer context (`layerId`, `layerTitle`,
  `layerDescription`), `fileSummary`, `explanation` + `explanationSource`
  (from matching describe hunk summaries), normalized `risk` (`critical`,
  `high`, `medium`, `low`, `none`), `requiresAttention`, evidence-backed
  `risks` (`kind: finding|security|attention`, `severity`, `title`, `detail`,
  `evidence`, optional `refId` and `question`;
  `requiresAttention` is true only when a risk carries a `question`, meaning
  the review could not settle it and a person has to decide. A question is
  kept only when the AI rates the harm of a wrong answer `high` or
  `critical`; otherwise its finding is published without it. A security
  concern appears on every hunk of its file, but its question only on the hunk
  it cites), `decision` (or null), `questions`, and
  overlapping human `feedback`.
- Risks come only from stored pipeline evidence: findings anchored to the
  hunk's file/line range, security concerns covering the file/layer, and
  describe hunk summaries flagged high/medium attention. They are never
  invented heuristics; explanations remain separate from evidence.
- `progress` aggregates `totalFiles`, `totalHunks`, `decided`, `approved`,
  `rejected`, `undecided`, `percent` (nearest round of decided/total, 0 when
  no hunks), `attentionTotal`/`attentionDecided`, `questionsTotal`/
  `openQuestions`, `commentsTotal`/`unresolvedComments`/`sentComments`,
  `appliedFeedback`, `pendingVerification`, `verifiedFeedback`,
  `reopenedFeedback`, and per-file counts.
- `PUT .../decision` upserts approve/reject for one hunk. The optional
  `comment` creates a human feedback comment anchored to the hunk
  (`startLine..endLine`), or updates the comment previously linked to that
  decision; later reject updates reuse the same comment instead of duplicating
  it. `DELETE .../decision` clears the decision (undo) and leaves feedback
  history intact. Unknown hunks return `404`, invalid decisions `400`. The
  response carries the decision, optional comment, and updated progress.
- `POST .../hunks/{hunkID}/questions` stores an explanation request carrying
  `hunkId` and `question`, publishes the usual `explanation_requested` event,
  and starts a server-side answer (`201`, `question.answering: true`). The
  answer comes from the review's describe pass session (see "Hunk question
  answers" below); the final text is stored as an ordinary explanation row
  linked by `requestId`/`hunkId`, the question becomes `answered`, and
  `explanation_submitted` is published. An MCP agent may still answer the same
  request with `submit_explanation`; whichever answer lands first wins and the
  other is rejected. The existing `POST .../explain` also accepts optional
  `hunkId` and `question`, and `POST .../explanations` accepts optional
  `requestId` to answer a specific open question. Without `requestId`, the
  oldest open request at the same file/line anchor is answered.
- Hunk question answers (server-side, ACP): every ACP-backed pipeline pass
  records its session id, adapter, model, reasoning, and cwd. The describe
  pass's session for the reviewed diff (`layergen.HashDiff` of the raw diff,
  table `pass_acp_sessions`, latest run wins) is the one a question forks:
  `session/fork` on that session under its saved cwd, with a prompt holding the
  hunk's header and lines plus the question. Read/search/think permissions and
  scoped file reads are the same as review passes; the original session is not
  modified. The answer is one ACP turn with a 10-minute timeout and no
  automatic retry.
  - If no session was saved for the diff, the adapter does not advertise
    `sessionCapabilities.fork`, or the fork fails, a fresh session runs in a
    temporary empty directory (the agent reads no repository files) with the
    run's hunk and file summaries added. The question records `forked:false`
    and, when a fork was attempted and failed, the reason is logged.
  - Question JSON gains `answering` (true while the answer streams),
    `forked` (the stored answer came from a fork), and `error` (why the
    server-side answer failed; empty otherwise). Failures leave the question
    `open`.
  - `GET .../sessions/{id}/questions/{questionID}/stream` is Server-Sent Events
    (`text/event-stream`). `delta` `{"text": chunk}` for each chunk, `done`
    `{"text": full}` once the answer is stored, or `failed` `{"error": msg}`.
    A reconnect replays the text streamed so far, so `delta` events start from
    the beginning. A stream opened after the answer settled gets `done` with
    the stored answer or `failed` with the stored error. Unknown questions and
    sessions answer `404`.
- Applied feedback: `POST .../feedback/{feedbackID}/applied` accepts optional
  `testEvidence` (commands run and observed outcome) with the note. Applying
  marks the comment resolved, records `appliedAt`/`appliedNote`/`testEvidence`,
  sets `verification: "pending"`, and publishes `feedback_applied` with the
  evidence. MCP `mark_feedback_applied` exposes the same optional
  `testEvidence` argument.
- Human verification: `POST .../feedback/{feedbackID}/verify` accepts
  `{status: "verified"|"reopened", note?}`. Only applied feedback can be
  verified (`409` otherwise). `verified` keeps it resolved and records
  `verificationNote`/`verifiedAt`; `reopened` reopens it (unresolved, back in
  `get_feedback` with prior evidence) and clears `verifiedAt`. Both publish a
  `feedback_verified` event.

## Submit Review

`Submit review` sends unresolved review comments to agent. Reviews are unlimited — reviewer can submit multiple times per session.

Behavior:

- submitting with zero unresolved comments is allowed (the agent receives an
  empty comment list), though there is nothing to act on
- only unresolved comments are included (resolved comments are excluded)
- publishes `review_submitted` event
- each submit creates a new event; agent picks up all via `get_pending_events`
- comments remain editable after submit; reviewer can add more and submit again

API:

```txt
POST /api/projects/{projectID}/sessions/{id}/submit-review
```

Submitted review includes:

- session ID
- comments
- submitted timestamp
- repo path
- touched files
- summary

## Explain Selection

Explanation requests are an API/MCP surface. The web UI creates them for
hunk questions (see [Review Canvas](#review-canvas-incremental-hunk-review)),
and agents/scripts can also use the range-based endpoints directly:

```txt
POST /api/projects/{projectID}/sessions/{id}/explain        {filePath, startLine, endLine, hunkId?, question?}
GET  /api/projects/{projectID}/sessions/{id}/explanation-requests
GET  /api/projects/{projectID}/sessions/{id}/explanations
POST /api/projects/{projectID}/sessions/{id}/explanations   {filePath, startLine, endLine, body, requestId?}
```

Flow:

1. A client posts an explain request for a line range (or supplies `hunkId` to
   anchor to a hunk; optional `question` carries reviewer text).
2. Agent sees the request via MCP (`explanation_requested` event, with optional
   `hunkId` and `question` fields).
3. Agent submits an explanation (`submit_explanation`, optionally with
   `requestId` to answer a specific question).
4. The explanation is stored on the session with `hunkId`/`requestId` (when
   matched to a request) and surfaced in events; the matching request resolves
   and a hunk question flips to `answered`.

## MCP Server

Start MCP server:

```sh
./gitlayers mcp
```

For interactive testing during development, `npm run mcp` (in
`internal/server/web/`) launches the MCP Inspector playground against this
command — see the web development section.

Default HTTP address:

```txt
127.0.0.1:55492
```

Override:

```sh
./gitlayers mcp --addr 127.0.0.1:6000
```

Owner-mode database override (same precedence as the root command: `--db`,
then config `[db].path`, then `GITLAYERS_DB`, then the default path):

```sh
./gitlayers mcp --db /path/to/review.db
```

`gitlayers mcp` never opens the review database itself — its tools talk to
the owning HTTP server over the same API the UI and CLI use (single-writer
discipline for SQLite). What happens on `-a` depends on the address:

- If a gitlayers server already listens there (the root CLI's), the MCP
  server joins it as a plain HTTP client. Repos the agent reviews are
  registered through `POST /api/projects` — the exact flow the CLI uses —
  and kept alive with the CLI's heartbeat, so they show up in that
  server's database and UI.
- If nothing listens, the MCP server starts an embedded HTTP server on the
  address, UI included. That embedded server owns the configured review
  database — `--db` > config `[db].path` > `GITLAYERS_DB` >
  `~/.gitlayers/gitlayers-v2.db` — so sessions and reviews written in this
  mode survive restarts like any server-owned data. An explicit path that
  cannot be opened is a hard error, never a silent fallback.

A foreign process holding the address is refused with a clear error instead
of producing confusing tool failures later.

MCP protocol is JSON-RPC over stdio, served with `mark3labs/mcp-go` (`internal/mcp/server.go`). It implements:

- `initialize`
- `ping`
- `tools/list`
- `tools/call`

Event delivery is poll-based via `get_pending_events` (never blocks); there is no push subscription method.

Protocol version is negotiated by the SDK (supports `2024-11-05` and newer).

Server info:

```txt
name: gitlayers
```

Version tracks `internal/version.Version`.

Capabilities advertised in `initialize`:

- `tools`

## Event Model

All review activity is tracked as events. Each event has a monotonically increasing `seq` number.

Event types:

- `explanation_requested` — reviewer asked for explanation on code lines (hunk questions also carry `hunkId` and `question`)
- `explanation_submitted` — agent submitted explanation for code lines
- `review_submitted` — reviewer submitted comments
- `feedback_sent` — reviewer sent comments to the agent
- `feedback_applied` — agent closed a sent comment with note and optional test evidence
- `feedback_verified` — reviewer verified or reopened applied feedback

Events are stored in the `events` table (one replay-safe log per project). Agent reads them via `get_pending_events` (non-blocking poll). Earliest-first per session; seq numbers are global and survive restarts.

## MCP Tools

### `request_code_review`

Joins the running gitlayers server or starts the embedded one (see
[MCP Server](#mcp-server)), registers the repo through the server API with
the CLI heartbeat, creates a review session, opens the browser, and returns
session info with the event cursor.

Input:

```json
{
  "repoPath": "/absolute/path/to/repo",
  "mode": "working",
  "baseRef": "",
  "headRef": "",
  "harness": "agy",
  "model": "gemini-3.8-flash-low"
}
```

`mode` can be:

- `working`
- `staged`
- `refs`

For `refs`, provide `baseRef` and `headRef`.

`harness` and `model` are optional and decide which agent harnesses run the
review passes. Each value resolves in this order: the explicit tool
parameter, then the project config (`.gitlayers/config.toml`,
`[harness.<pass>]` before `[harness]`), then the global config
(`~/.gitlayers/config.toml`), then the built-in defaults. The layers pass
(the pipeline's first pass) decides whether a harness is configured at all.

#### Clarify (`needs_input`)

If neither the tool call nor any config file selects a harness,
`request_code_review` returns a **normal result** (never an error) and
starts nothing — no project, no session:

```json
{
  "status": "needs_input",
  "question": "Which harness should run this review?",
  "options": [
    { "name": "agy", "defaultModel": "gemini-3.8-flash-low", "structuredOutput": true, "readOnlySandbox": true },
    { "name": "codex", "defaultModel": "gemini-3.8-flash-low", "structuredOutput": true, "readOnlySandbox": true },
    { "name": "opencode", "defaultModel": "gemini-3.8-flash-low", "structuredOutput": true, "readOnlySandbox": false },
    { "name": "claude", "defaultModel": "gemini-3.8-flash-low", "structuredOutput": true, "readOnlySandbox": false }
  ]
}
```

The calling agent relays the question to the user, then calls
`request_code_review` again with the chosen `harness` (and optionally
`model`). An unknown `harness` value fails closed with a tool error naming
the supported options (`agy`, `codex`, `opencode`, `claude`) — the same fail-closed
rule the pipeline enforces at launch. `model` ids pass through to the
harness CLI unvalidated.

#### Start (`started`)

When a harness is resolved — explicitly, or from project/global config —
the review starts immediately (no clarify) and the result echoes exactly
what will run:

```json
{
  "status": "started",
  "sessionId": "...",
  "url": "http://127.0.0.1:55492//project/<id>/overview",
  "projectID": "...",
  "files": 3,
  "summary": "...",
  "lastEventSeq": 0,
  "harness": "agy",
  "model": "gemini-3.8-flash-low",
  "passes": [
    { "name": "layers", "harness": "agy", "model": "gemini-3.8-flash-low" },
    { "name": "describe", "harness": "agy", "model": "gemini-3.8-flash-low" },
    { "name": "security", "harness": "agy", "model": "gemini-3.8-flash-low" },
    { "name": "review", "harness": "agy", "model": "gemini-3.8-flash-low" }
  ]
}
```

`harness`/`model` mirror the layers pass; `passes` lists every pass in
pipeline order — per-pass `[harness.<pass>]` config overrides where set,
the shared values otherwise. The calling agent can state the decision
verbatim, e.g. "Running your review with agy (gemini-3.8-flash-low)".

After this returns, periodically call `get_pending_events` with `sessionId` and `lastEventSeq` to detect new events.

### `get_pending_events`

Non-blocking poll for new events. Returns immediately — never blocks. Call this periodically between user interactions.

Input:

```json
{
  "sessionId": "...",
  "afterSeq": 0
}
```

Use `lastEventSeq` from `request_code_review` for initial `afterSeq`. Update `afterSeq` to the latest `seq` from returned events on each call.

Output:

```json
{
  "sessionId": "...",
  "events": [
    {
      "seq": 1,
      "type": "explanation_requested",
      "sessionId": "...",
      "explanationRequest": {
        "id": "...",
        "filePath": "main.go",
        "startLine": 12,
        "endLine": 18,
        "hunkId": "8f3c1a2b4d5e6f70",
        "question": "Why is the guard checked twice?"
      }
    }
  ],
  "count": 1,
  "lastSeq": 1
}
```

Event types in `events` array:

- `explanation_requested` — reviewer wants explanation or asked a hunk question (has `explanationRequest` field, including optional `hunkId` and `question`)
- `explanation_submitted` — agent submitted explanation (has `explanation` field)
- `review_submitted` — reviewer submitted comments (has `review` field with comments array)
- `feedback_sent` — reviewer sent comments to the agent
- `feedback_applied` — agent closed a sent comment
- `feedback_verified` — reviewer verified or reopened applied feedback

### `get_review_result`

Returns the latest submitted review for a session. Call after `get_pending_events` returns a `review_submitted` event.

Input:

```json
{
  "sessionId": "..."
}
```

Returns submitted review or error if no review submitted yet. Multiple reviews can be submitted per session; this returns the most recent.

The result also carries the session's staleness verdict:

```json
{
  "sessionId": "...",
  "summary": "…",
  "comments": [ … ],
  "stale": true,
  "staleReason": "diff_changed",
  "warning": "This review is stale (diff changed since review) — confirm with the user before editing code against it."
}
```

- `stale` is false with `staleReason: ""` and no `warning` for a fresh session
- `staleReason` is `diff_changed` (the live diff no longer matches the diff the
  review was made against) or `superseded` (a newer review exists for the project)
- when stale, relay `warning` to the user verbatim and confirm before editing
  code against this review

### `get_review_progress`

Read-only current hunk review state for a session. It calls the existing
`GET /api/projects/{projectID}/sessions/{id}/hunks` endpoint, so returned
priorities, decisions, questions, and progress match the web UI.

Input:

```json
{
  "sessionId": "...",
  "filePath": "optional/exact/path.go"
}
```

`filePath` is optional and matches exactly; when supplied, only that file's
hunks are returned. The `progress` object remains session-wide and includes
decision totals, attention coverage, questions, comments, and per-file counts.
Each hunk includes its evidence-backed `risk`/`risks`, `requiresAttention`,
human `decision` (or null), questions, and overlapping feedback. This tool
does not write decisions or change progress; reviewers make those changes in
the web UI.

### `cancel_review`

Input:

```json
{
  "sessionId": "..."
}
```

Deletes the session on the server (`DELETE /api/projects/{projectID}/sessions/{id}`): its events, explanation requests, and explanations are removed. Reviewer comment history survives — rows detach from the session (linkage NULLed) and stay visible in the UI. Returns `cancelled` status; unknown sessions return an error.

### `resolve_feedback`

Mark a feedback comment as resolved after the AI agent has applied the requested change. The comment remains visible in the web UI with a resolved indicator (green badge, dimmed). Submit review only sends unresolved comments.

Input:

```json
{
  "sessionId": "...",
  "commentId": "abc123"
}
```

Returns `resolved` status. Returns error if session or comment not found.

### `get_feedback`

Fetch the reviewer comments that were sent to you and are still unresolved — the agent side of the "Send to agent" gate. Comments the reviewer never sent are invisible here, and comments they resolved since are dropped. A verified (resolved) comment stays out; a reopened comment returns here with the reviewer's `verificationNote` plus the previous `appliedNote` and `testEvidence` so you can see why it came back. Call after `get_pending_events` reports a `feedback_sent` or `feedback_verified` event, or whenever the reviewer says they sent comments.

Input:

```json
{
  "sessionId": "..."
}
```

Response:

```json
{
  "sessionId": "...",
  "staleness": "diff_changed",
  "stale": true,
  "staleReason": "diff_changed",
  "warning": "This review is stale (diff changed since review) — confirm with the user before editing code against it.",
  "summary": "1 files changed with ...",
  "comments": [
    {
      "id": "abc123",
      "filePath": "main.go",
      "startLine": 1,
      "endLine": 2,
      "body": "Rename this for clarity.",
      "createdAt": "2026-05-15T...",
      "sentAt": "2026-05-15T...",
      "status": "stale",
      "appliedNote": "Renamed value() to count().",
      "testEvidence": "go test ./... — PASS",
      "verification": "reopened",
      "verificationNote": "Edge case still fails."
    }
  ]
}
```

- `staleness` is the session-level verdict: `fresh`, `diff_changed` (the live
  diff no longer matches the diff the session was created against), or
  `superseded` (a newer session exists for the project)
- `stale`/`staleReason` restate the verdict as a machine-readable block —
  `false` with `""` for a fresh session — and `warning` is a fixed string to
  relay to the user verbatim when stale (absent when fresh)
- `status` collapses staleness per comment to `fresh` or `stale`; a stale
  anchor means re-check the code around it before editing
- a reopened comment also carries the previous `appliedNote`/`testEvidence`
  and the reviewer's `verificationNote` (absent when empty)
- `summary` is the session's AI summary, for context

After applying a comment's change, close it with `mark_feedback_applied`.

### `mark_feedback_applied`

Close a comment after you applied the requested change. Resolves the comment (same effect as `resolve_feedback`), records your note and optional test evidence, and sets the comment's human verification to `pending` so the reviewer sees `Applied by agent: <note>` and the evidence in the UI. Only comments the reviewer actually sent to you (i.e. visible via `get_feedback`) can be closed — unknown or unsent comments are rejected with a clean error. The plain `resolve_feedback` tool stays unchanged and still works regardless of the gate. The reviewer verifies or reopens applied feedback in the UI; reopening returns the comment to `get_feedback`.

Input:

```json
{
  "sessionId": "...",
  "commentId": "abc123",
  "note": "Renamed value() to count()",
  "testEvidence": "go test ./... — PASS (3 tests)"
}
```

`note` is optional (one line describing the applied change). `testEvidence`
is optional: commands run and the observed outcome, shown to the reviewer for
verification. The note and evidence are stored on the comment and in a
`feedback_applied` event; the response echoes `status: "applied"` and
`verification: "pending"`.

### `submit_explanation`

Submit an explanation for specific code lines. Call when `get_pending_events` returns an `explanation_requested` event. For hunk questions, `explanationRequest` carries `hunkId` and `question`; pass the same `filePath`/`startLine`/`endLine` and optionally `requestId` (the `explanationRequest` id) to answer that specific question.

Input:

```json
{
  "sessionId": "...",
  "filePath": "main.go",
  "startLine": 12,
  "endLine": 18,
  "explanation": "This changes validation path...",
  "requestId": "optional explanation request id"
}
```

Creates `explanation_submitted` event. Explanation appears inline in reviewer's browser and answers the matched hunk question.

## Agent Flow

Recommended agent flow:

1. Call `request_code_review` → get `sessionId` + `lastEventSeq`
   - `status: "needs_input"` instead? Relay the question and options to the user, then re-call with their chosen `harness` (and optionally `model`)
2. Periodically call `get_pending_events` with `sessionId` + `afterSeq`
3. On `explanation_requested` → call `submit_explanation` (pass `requestId` when answering a hunk question; a hunk question is the same event with `hunkId`/`question`)
4. On `review_submitted` → call `get_review_result` to get comments; on `feedback_sent` or `feedback_verified` → call `get_feedback` to get the comments the reviewer sent you (reopened ones reappear with context)
5. Apply each comment as a code change, then close it: `mark_feedback_applied` with a short note and `testEvidence` (resolve + record; reviewer verifies or reopens in the UI), or plain `resolve_feedback` with the comment `id`
6. Update `afterSeq` from `lastSeq` after each poll

## HTTP API Summary

### Phone link

These answer only to requests from this computer, and never through the tunnel.

All take `?project=<id>` to scope the link to one project.

- `GET /api/tunnel` — `{state: "off"|"starting"|"on", provider?, url?, error?, providers: [{id, name, about, private, installed, installCommand?, downloadUrl}]}`. `url` is the pairing link and carries the key.
- `POST /api/tunnel?provider=<id>` — start; answers when the tunnel is connected. A tunnel already running is reused. `409` when the program is missing, `429` when starts are too close or rate limited, `502` when it failed.
- `DELETE /api/tunnel` — stop, or cancel a start.
- `POST /api/tunnel/install?provider=<id>` — run that provider's install command.

### Model settings

- `GET /api/settings/models` — the global model settings (`defaultProvider`,
  `defaultModel`, `defaultEffort`, `steps`, `providers`).
- `PUT /api/settings/models` — replace those settings; body is the same
  JSON. Writes the global `~/.gitlayers/config.toml` atomically and
  returns the reloaded settings. Invalid input is `400` with `{"error": …}`.
  Each `steps.<step>` carries `disabled` (boolean, default `false`) for
  describe, security, review and diagrams; `disabled: true` on `layers` is
  `400`. It maps to `[harness.<step>] enabled = false` (the key is removed
  when enabled) and applies to the next run. An optional `forEngineer`
  (boolean) maps to `for_engineer`; leave it out for the step's default.
  Protected by the same Host/Origin guard as every mutating route.
- `GET /api/settings/models/{provider}` — model suggestions for `agy`,
  `opencode`, `codex` or `claude` as `{"models": [...]}`. Unknown providers
  are `404`.

### GitHub reviews

From Projects, enter a repository or pull request URL. Bookmark a list with
`/gh/owner/repo/pulls?q=is%3Aopen&page=2`, a stack with
`/gh/owner/repo/stacks` or a preview with `/gh/owner/repo/pull/42`.
The browser distinguishes confirmed stacks from inferred branch chains.
Open a pull request to review its snapshot, description, commits and layers
in a separate project. Local suggestion writes are disabled for snapshots.

- `POST /api/pulls/resolve` — resolve a repository, stack list or PR. A PR list
  (`{url: …/pulls, state, scope, page, perPage}`) returns each row with
  `additions`, `deletions`, `comments`, `checks` (`{passed, failed, pending,
  total, items: [{name, state, detail, url}]}`), `tasksDone`, `tasksTotal`,
  `stackPosition` and `stackSize` (`0` outside a GitHub stack), plus
  `counts: {open, closed}`. Rows are enriched with one batched GraphQL query
  and the counts with one more; a failed enrichment leaves those fields empty
  and adds a notice, and the list still loads. `scope` is `""` (all, default),
  `authored`, `assigned`, `involves` or `review-requested` (matched against the
  token's account, `@me`). A scoped list is read through GitHub search, so
  counts are search totals and may lag GitHub by a short time. `scope` is
  rejected on stack URLs (`400 invalid_scope`), and a provider without list
  support answers `501` for a scoped list.
- `POST /api/pulls/open` — open an isolated PR review (`{url}` → `200` with the
  project, session and snapshot metadata). A PR with more than 300 changed files,
  or one whose single-diff read GitHub refuses with `406`, does not open inline:
  the request answers `202 {jobId}` and starts a background checkout job (see
  below). Other PRs are unchanged.
- `GET /api/pulls/jobs/{id}` — poll a checkout job:
  `{state: running|done|failed, steps: [{id, label, status: pending|running|done|failed, percent?, detail?}], project?, error?}`.
  `steps` are `cache`, `fetch`, `worktree`, `diff`, `snapshot`. `percent` (0–100)
  comes from `git --progress` for the running step. `project` is set when
  `state` is `done`; `error` is set when `failed` (`cancelled` after a cancel).
  Unknown ids return `404`.
- `DELETE /api/pulls/jobs/{id}` — cancel a running job (returns the job view).
  The job removes the worktree it created; the bare cache clone is kept.
- `GET /api/pulls/worktrees` — tracked large-PR checkouts:
  `[{id, repo, number, path, sizeBytes, createdAt, lastUsedAt, projectId}]`.
  Checkouts live under `<user cache>/gitlayers/large-pulls/` (`repos/`
  bare partial clones, `worktrees/`, `snapshots/`, `registry.json`); nothing
  is written to user repositories. Checkouts unused for 14 days are removed
  when the server starts. Network access uses `gh auth git-credential`, so a
  large PR needs `gh` installed and logged in for github.com; without it the
  `fetch` step fails. Tokens are never placed in URLs, config or logs.
- `DELETE /api/pulls/worktrees/{id}` — remove a checkout: its worktree, its
  snapshot, its project row, and the bare clone when it was the repository's last
  checkout. `404` if unknown; `409 job_running` while a job for that repository
  runs; `409 delete_refused` if any path resolves (through symlinks) outside the
  cache directory, in which case nothing is deleted.
- `GET /api/pulls/project/{projectID}` — read saved PR metadata.
- `PATCH /api/pulls/description` — write a PR description to GitHub
  (`{url, body, expectedBody}` → `{body}`; `409` when GitHub's body no longer
  equals `expectedBody`).
- `POST /api/pulls/conversation` — read a PR's issue comments, reviews and
  inline review comments (`{url}` → `{number, url, comments, reviews,
  reviewComments, notices?}`). Read-only; loaded only when the PR preview or
  Overview conversation section is opened. Each inline comment has `resolved`
  from its review thread. If the thread read fails, every comment shows
  `resolved: false` and a notice says so.
- `GET /api/pulls/project/{projectID}/conversation` — the same read for a saved
  PR project, using its stored target.
- `POST /api/pulls/detail` — PR metadata (`{url}` → `{title, headSha, baseRef,
  headRef, state, isDraft, locked, mergeable, mergeState, reviewDecision,
  requiredApprovals, headBranchExists, mergedBy, mergedAt, mergeCommitSha,
  mergeCommitUrl, author, reviewers, assignees, labels, milestone, projects,
  linkedIssues, deployments, participants, checks, commits, forcePushes,
  comments, approvals, viewerLogin, canWrite, mergeMethods}`). `mergeState` is
  `clean|unstable|blocked|behind|dirty|draft|unknown`; `reviewDecision` is
  `approved|changes_requested|review_required` or empty; `requiredApprovals` is
  `0` when unknown or not readable. List fields are never `null`. Projects come
  back empty when the token lacks the Projects scope (`read:project`); that is
  not an error.
- `POST /api/pulls/options` — `{url}` → assignable `users`, repository `labels`
  and open `milestones`.
- `POST /api/pulls/action` — one write to GitHub, then the fresh detail
  response. Body `{url, action, …}`; actions: `set-reviewers` and
  `set-assignees` (`logins` is the complete desired set), `request-review-and-assign`
  (`logins`), `set-labels` (`labels`), `set-title` (`title`, 1–256 characters,
  single line), `set-milestone` (`number`; `0` clears), `convert-to-draft`,
  `ready-for-review`, `close`, `reopen`, `lock`, `unlock`, `comment` (`body`,
  non-blank, at most 65536 characters), `restore-branch` (recreates the head
  branch at its last known commit; `409` `branch_exists` if it is present),
  `delete-branch` (only for a merged or closed, same-repo PR; `409`
  `branch_missing` if already gone), `revert` (opens a revert PR; the response
  carries `revertUrl`, empty for other actions), and `merge` (`method`
  `squash|merge|rebase` plus `expectedHeadSha`). `merge` answers `409` with
  code `head_moved` when the head changed, and sends the SHA to GitHub.
  Unknown actions or invalid fields are `400` and never reach GitHub. Protected
  by the same Host/Origin guard as every mutating route. Providers without
  metadata support answer `501`.

See [Pull requests](PULLS-API.md) for the provider and snapshot contracts.

`POST /api/projects/{projectID}/sessions/{id}/github/pr-comments` publishes
selected unresolved human comments after confirmation in Comments. Supply
`pr` (number or URL), optional `commentIds`, `sides` and `transport` (`gh`
by default, or `api` using `GITHUB_TOKEN` or `GH_TOKEN`). The server checks
PR coordinates before posting, appends `comment by gitlayers`, and records
deliveries for retries. Local submission does not publish to GitHub.
See [GitHub delivery](GITHUB-API.md) for request and result examples.

Change-stack endpoints (what the web UI uses):

```txt
GET /api/projects/{projectID}/change-stack/overview
GET /api/projects/{projectID}/change-stack/revision
GET /api/projects/{projectID}/change-stack/layers/{layerID}
POST /api/projects/{projectID}/change-stack/layers/{layerID}/diagrams  (draw that layer's diagrams only; answers {"count": n})
GET /api/projects/{projectID}/change-stack/blast
GET /api/projects/{projectID}/change-stack/files          (every file WITH its full diff, bulk-loaded once by the files view)
GET /api/projects/{projectID}/change-stack/files/{path}  (one file with its full diff; fallback only; optional ?context=N widens git context, N clamped 1..200)
GET /api/projects/{projectID}/change-stack/pipeline
GET /api/projects/{projectID}/change-stack/pipeline/log?pass=<name>  (captured agent stdout per pass)
GET /api/projects/{projectID}/change-stack/pipeline/inputs?pass=<name>  (per-invocation inputs: prompt, command line, staged payloads)
GET /api/projects/{projectID}/change-stack/pipeline/stream   (SSE: pipeline status until terminal)
POST /api/projects/{projectID}/change-stack/pipeline/retry
POST /api/projects/{projectID}/change-stack/pipeline/stop  (graceful: SIGTERM to harness process groups, 3s grace; body {"pass":"<name>"} stops only that pass, 409 if it is not running)
POST /api/projects/{projectID}/apply-suggestion    (write a suggested change into the working tree)
GET /api/projects/{projectID}/reviews              (submitted review history, newest first)
```

`overview` returns the whole stack view model: PR card, stats, summary,
findings, pre-merge checks, security review, and summarized layers (sections
dropped). `layers/{layerID}` returns one layer with full diff sections. The
single-file endpoint accepts `?context=N` (clamped 1..200) to return that
file's diff with wider git context; absent keeps the default 3 lines, an
invalid value is `400`, and GitHub pull snapshots keep their stored diff
because they cannot widen it.
`blast` returns `{ stats, nodes, edges, securityConcerns }` for the
Security blast-radius page. `pipeline` returns the generation state machine
(`overall` plus per-pass status, harness, model, duration, error); `retry`
resumes from a failed pass (`202`) or reports a run in flight (`409`).
`revision` returns a cheap revision key used for 2s polling. Layer grouping
(`--layers-json`), findings/diagrams/blast radius (`--findings-json`), and
the review scope (`--base`, default working tree) are set from the CLI flags
of the owning server process.

`apply-suggestion` takes `{ filePath, startLine, endLine, code }` and
replaces lines `startLine..endLine` (1-based, inclusive) of `filePath` in
the reviewed repo with `code`. It backs the "Apply changes" button on
explicit `suggestion` fences in anchored review findings and comments.
An empty suggestion deletes the selected lines. Ordinary code examples
never offer an edit. Remote comments and historical suggestions are previews.
Descriptions, comments, and answers share GitHub-flavored Markdown, highlighted
code, and local Mermaid and Graphviz rendering. Use Source, Fit and zoom
to inspect a diagram. Invalid diagrams preserve the source and diagnostic.
The next stack poll rebuilds from the changed diff, so
the applied edit appears in the UI immediately and the pipeline card marks
the previous run's artifacts stale.

Project registry and health:

```txt
GET    /api/health                                  ({"status":"ok"} — no project fields)
GET    /api/status                                  (read-only ops summary: server version + per-project branches, latest run, unresolved comment count — what `gitlayers status` reads)
GET    /api/projects                                (list registered projects, oldest first)
POST   /api/projects                                (register/join with {"repoPath"})
DELETE /api/projects/{projectID}                    (close: delete the project and its review state)
POST   /api/projects/{projectID}/heartbeat          (called by CLI processes every 10s)
```

`GET /api/projects` returns
`[{ id, repoPath, repo, createdAt, lastPing, pinned }]`. The server expires
projects whose `lastPing` is older than 45s unless `pinned` (MCP-owned).

Project-scoped routes:

```txt
POST   /api/projects
POST   /api/projects/{projectID}/heartbeat
GET    /api/projects/{projectID}/live
GET    /api/projects/{projectID}/sessions
POST   /api/projects/{projectID}/sessions
GET    /api/projects/{projectID}/sessions/{id}
DELETE /api/projects/{projectID}/sessions/{id}
POST   /api/projects/{projectID}/sessions/{id}/explain
POST   /api/projects/{projectID}/sessions/{id}/feedback
DELETE /api/projects/{projectID}/sessions/{id}/feedback/{feedbackID}
PATCH  /api/projects/{projectID}/sessions/{id}/feedback/{feedbackID}/resolve
POST   /api/projects/{projectID}/sessions/{id}/feedback/send-to-agent
GET    /api/projects/{projectID}/sessions/{id}/feedback/pending
GET    /api/projects/{projectID}/sessions/{id}/feedback/applied
POST   /api/projects/{projectID}/sessions/{id}/feedback/{feedbackID}/applied
GET    /api/projects/{projectID}/sessions/{id}/agent-payload
POST   /api/projects/{projectID}/sessions/{id}/submit-review
POST   /api/projects/{projectID}/sessions/{id}/explanations
GET    /api/projects/{projectID}/sessions/{id}/explanations
GET    /api/projects/{projectID}/sessions/{id}/explanation-requests
GET    /api/projects/{projectID}/sessions/{id}/hunks
GET    /api/projects/{projectID}/sessions/{id}/progress
PUT    /api/projects/{projectID}/sessions/{id}/hunks/{hunkID}/decision
DELETE /api/projects/{projectID}/sessions/{id}/hunks/{hunkID}/decision
POST   /api/projects/{projectID}/sessions/{id}/hunks/{hunkID}/questions
GET    /api/projects/{projectID}/sessions/{id}/questions/{questionID}/stream   (SSE: delta/done/failed)
POST   /api/projects/{projectID}/sessions/{id}/feedback/{feedbackID}/verify
GET    /api/projects/{projectID}/sessions/{id}/events?after={seq}   (review events after a sequence; [] when none, 404 off-project)
```

The hunk catalog, human decisions, hunk questions, progress, test evidence and
verification contract is specified in [REVIEW-API.md](./REVIEW-API.md).

## Context Lines

Git diff context defaults to 3 lines.

`ContextLines` is accepted by server request structs and query parsing for live diff. Values:

- `<= 0` becomes `3`
- `> 200` becomes `200`

## State And Persistence

Review state lives in a local SQLite database (via `internal/store`) — the
source of truth for the server:

- projects (with `active` / `pinned` / `stale` lifecycle state)
- branches (one row per repo branch the server saw; refreshed when the
  reviewed diff changes)
- sessions (including the raw unified diff each was created against)
- comments (human feedback and submitted agent snapshots, with resolved
  status, agent apply note/test evidence, and human verification state)
- hunk decisions (human approve/reject per session hunk; human-only writes)
- hunk questions/answers (explanation requests and explanations carrying
  `hunkId`/`requestId`) and review events (`explanation_requested`,
  `explanation_submitted`, `review_submitted`, `feedback_sent`,
  `feedback_applied`, `feedback_verified`) — the replay source after a restart
- explanations, explanation requests
- pipeline runs (state, pid, per-pass records, harness error output)
- summaries and diagrams imported or recorded per pipeline run

Browser state (viewed files, UI selections, composer drafts) is in memory per
tab; refreshing the page resets it. The hash route (project + layer + file)
is the shareable part of the URL.

### Database location

The server resolves the database file in this order:

1. `--db` flag: `gitlayers ~/repo --db /path/to/review.db`
2. config `[db].path` (`~` expands; `:memory:` gives an ephemeral database)
3. `GITLAYERS_DB` environment variable
4. default: `~/.gitlayers/gitlayers-v2.db`

The directory is created with `0700` and the file kept `0600`. The schema is
declared with Laravel's schema builder in the `0001_init` migration and
applied by Laravel's migrator at `Open`; re-opening an already-migrated
database applies nothing. A database from the pre-Laravel runner is moved
aside and replaced by a fresh one (see [Upgrade path](#upgrade-path)).

### Restart behavior

Stopping the server and starting it again on the same database restores
projects, sessions, comments (with resolved state), explanations, the review
event log, and the review history served by `GET .../reviews`. Projects whose
CLI process stopped heartbeating are marked `stale` in the database and stay
out of the live project list; a late heartbeat revives them. Pipeline
results are served from the newest recorded run row, so the UI keeps
reporting the last run's state after a restart (flagged stale when the
diff moved on).

### Graceful shutdown

SIGINT/SIGTERM (including `gitlayers stop`) run a graceful sequence on the
server process: live AI pipelines are canceled first — each harness runs in
its own process group and dies with the pass — then in-flight HTTP requests
drain with a 5s deadline, pipeline goroutines record their terminal run
rows, the store closes (WAL checkpoint happens on close), and finally the
server drops its own pid-file entry. A second signal exits immediately. A
run interrupted this way is recorded as `errored` with the harness cancel
reason, so the UI shows the failure instead of spinning.

### Orphaned runs after a crash

A server killed outright (`SIGKILL`, power loss) cannot finish its run rows:
they stay `running` in the database. The next server boot repairs that
before serving — every `running` row becomes `errored` with
`error_message = 'interrupted by server restart'`. Seeing that message is
the expected mark of a crashed run, not a bug: the UI reports the run as
failed and offers the usual retry.

Passes left `starting` by that process are not failed at boot. The watchdog
(which starts right after boot) fails each one once its heartbeat is older
than 15s, with `failureReason: stalled`, and then retries that pass once on
its own, rebuilding the stored run from its snapshot (see "Stalls"). The
retry re-runs only that pass; the crashed run's other results stay. A second
crash during that retry leaves the pass failed.

The database is single-owner (see "Single-owner lock"), so a boot never races
a live process for these rows.

### Branch sweep (gone branches)

Branches are first-class rows: every branch the server saw gets one, and
pipeline runs, sessions, diagrams and events hang off it. When a branch is
merged and then deleted in its repo — the normal end of a review branch —
its row is stale data, and the sweep cleans it up:

- **On every server boot** (right after the orphan-run repair) each
  branches row is checked against its repo with
  `git rev-parse --verify --quiet refs/heads/<name>`. A gone ref deletes
  the row; the foreign-key cascades remove that branch's runs, summaries,
  diagrams, sessions, explanations, explanation requests and events.
- A **repo directory that no longer exists** counts as finished work: all
  of its branch rows are swept.
- Present branches are kept — merged or not. The boot sweep never touches
  merged-but-present branches; the CLI's `--merged` flag sweeps those on
  demand (base is `main`, else `master`).

The **project row always stays** — the sweep sweeps branches, never
projects. **Comment history always survives**: comments detach (their
session and branch references go NULL) and keep their `branch_name`
snapshot, so old feedback stays readable after the branch and its sessions
are gone. Each sweep logs one line per branch:

```txt
swept <project path> <branch>: N runs, M sessions, K comments kept
```

The manual sweep (dry run by default) is [`gitlayers sweep`](#gitlayers-sweep).

### Run retention (prune)

Pipeline runs are kept under a simple retention rule — a run survives when

- it is among the **newest 20 of its project**, or
- it was created within the last **30 days**.

Everything else is deleted. The delete cascades to the run's summaries and
diagrams; **comment history always survives** (comments detach — their run
reference goes NULL — and keep their text), and the project row always
stays. **Review events are never pruned by run retention**: events are
session-scoped (they hang off sessions, which cascade from branches, not
runs), so old events only go when their session or branch does.

The policy runs in three places:

- **On every server boot**, right after the gone-branch sweep.
- **After every run reaches a terminal state** (successful, errored, or the
  ready skip), for that run's project — so a busy project never grows past
  the window between runs.
- On demand via [`gitlayers prune`](#gitlayers-prune), dry run by
  default, with `--keep` / `--days` overrides and an optional `--vacuum`.

Each application logs one line per affected project:

```txt
pruned <project path>: N of M run(s) deleted, K kept
```

With `GITLAYERS_PIPELINE_DEBUG=1` the boot prune additionally reports the
surviving run count and the database file size.

### Harness output bound (raw_output)

The `raw_output` capture of a pipeline run is bounded where it becomes
durable: while a run is in flight the store keeps a trailing 1 MiB window
(`MaxRawOutputBytes`, failures surface at the end of stdout). When the run
reaches a terminal state the adapter rewrites the column once into the
final bounded form — the **first 8 KiB**, an elision note
(`[gitlayers] output elided: N bytes omitted`), and the **last 64 KiB**.
layergen's in-memory capture (32 MiB) is untouched and stays available for
parsing; only the bounded form is stored, so a captured row never exceeds
~72 KiB.

### Legacy import (one-time, best-effort)

On the first open of an empty database, the server imports pre-SQLite
history if present: `<repo>/.git/gitlayers/reviews.json` (submitted reviews
→ sessions + agent comments) and the pipeline's `findings-output.json`
(summaries + diagrams, anchored to a synthetic finished run). The import is
guarded per project (`meta` table) and never fails the server start; errors
are logged only.

## Operations

The operator runbook for the review database and the server process: where
the data lives, how to back it up and restore it, what the single-owner
lock means, how schema upgrades happen, and what to do after a crash. The
data-model semantics live in [State And Persistence](#state-and-persistence);
this section is the procedure view.

### Backup and restore

Everything the server persists is a single SQLite file, resolved in this
order (details in [Database location](#database-location)):

1. `--db` flag
2. config `[db].path`
3. `GITLAYERS_DB` environment variable
4. default: `~/.gitlayers/gitlayers-v2.db`

**No automatic snapshots.** The binary does not write backup files. Keep
your own copies of the database if you need one.

**Manual backup.** Stop the server first (`gitlayers stop` or SIGINT) —
the single-owner lock below keeps other gitlayers processes out anyway,
and the graceful close checkpoints the WAL so the `.db` file alone is
complete. Then copy the file, or use the sqlite3 CLI:

```sh
sqlite3 ~/.gitlayers/gitlayers-v2.db ".backup '/backups/gitlayers-$(date +%F).db'"
```

A plain file copy **while the server runs** is not a reliable backup:
recent commits can sit in the `-wal` sidecar and never reach the copy.

**Restore.** Stop the server, remove the old file's stale `-wal`/`-shm`
sidecars (they belong to the old write-ahead log and must not be paired
with the restored file), put the backup in place, start again. The
`.lock` sidecar needs no attention — its lock died with the stopped
server. Optional sanity check before starting:

```sh
sqlite3 /path/to/restored.db "PRAGMA integrity_check;"
```

### Single-owner lock

A file-backed database belongs to exactly one gitlayers process at a
time. Opening it takes an exclusive non-blocking `flock` on the sidecar
`<db>.lock`, held until the store closes, and the owner stamps its pid
into the sidecar. A second opener fails fast — it never waits — with the
`database in use` error (`store.ErrDatabaseLocked`), naming the holder's
pid and the join hint:

```txt
database in use by another gitlayers process (pid 12345) — stop the
server or join it with `gitlayers -a <addr>` (~/.gitlayers/gitlayers-v2.db)
```

Enforced everywhere a gitlayers process opens the file:

- a second **server** refuses to open a database a running server owns;
- `gitlayers sweep` and `gitlayers prune` **refuse** while a server owns
  the database — stop the server first, or work through the running one;
- `gitlayers doctor` turns the same failure into its database check
  result, reporting the holder's pid and the stop-or-join hint (it opens
  and immediately closes the store);
- `gitlayers mcp` never opens the file at all while a healthy server
  answers on the address: it joins as an HTTP client instead.

The escape hatch is joining, not concurrent opening:
`gitlayers -a <addr> <repo>` registers the repo with the running server.

After a crash there is no stale lock to clean up: the kernel drops the
`flock` when the owning process dies and the next `Open` takes it. The pid
left behind in the sidecar may name a dead process — that is harmless.

### Upgrade path

The schema is defined by Laravel migrations using Laravel's schema builder
(`0001_init`), applied by the same `Open` that starts the server (or runs
`sweep`/`prune`/`doctor`). Each migration runs in a single transaction together
with its `migrations` row, so a failure leaves no partial schema behind.
Re-opening an already-migrated database applies nothing. The database is
assumed fresh: there is no in-place schema upgrade from older layouts.

A database written by the pre-Laravel migration runner (it has app tables but
no Laravel `migrations` table) is never modified or deleted. The first `Open`
that acquires the single-owner lock renames the file and its `-wal`/`-shm`
sidecars to `<name>.pre-laravel-<unix time>` (a collision gets a `-2`, `-3`, …
suffix so nothing is overwritten), logs one line, and creates a fresh
migrated database at the original path. If another process holds the lock the
old database is left untouched; if the file is not a gitlayers database, or
records a migration newer than this binary knows, `Open` returns an error and
leaves the file unchanged. The earlier default `~/.gitlayers/gitlayers.db`
is no longer copied: this version uses `~/.gitlayers/gitlayers-v2.db` and
leaves the old file alone. Stop an older gitlayers server before upgrading.

Connections run with `synchronous=NORMAL` in WAL mode: commits survive a
crash of the application, and only a power loss can drop the most recent
commits.

Read the applied migrations with:

```sh
sqlite3 ~/.gitlayers/gitlayers-v2.db \
  "SELECT migration, batch FROM migrations ORDER BY id;"
```

### Data management at a glance

The full semantics are in [Branch sweep](#branch-sweep-gone-branches),
[Run retention](#run-retention-prune) and
[Harness output bound](#harness-output-bound-raw_output). The operator
summary:

| Concern | Policy | Applied |
| --- | --- | --- |
| Pipeline runs | keep the newest **20** per project and everything newer than **30 days** | every server boot, every run reaching a terminal state (per project), and `gitlayers prune` |
| Gone branches | branch rows and their cascaded runs/sessions deleted; merged-but-present branches only with `--merged` | every server boot, and `gitlayers sweep` |
| Comment history | always survives both — rows detach (session/branch/run reference NULLed) and keep their `branch_name` snapshot and text | — |
| Review events | session-scoped, never run-pruned; they go only when their session or branch does | — |
| Run `raw_output` | stored bounded: first **8 KiB** + elision note + last **64 KiB** (~72 KiB max per row) | terminal write of each run |
| `:memory:` database | config `[db] path = ":memory:"` is ephemeral: nothing survives the process | — |

Both deletion CLIs are dry-run by default (`--live` writes), and
`gitlayers prune --vacuum` only acts together with `--live`.

### Diagnostics

- **`gitlayers doctor`** — one PASS/FAIL line per check with a fix hint:
  config, database, harnesses, server, environment
  ([details](#gitlayers-doctor)). Exits `0` only when every check passes,
  `1` otherwise. The database check opens the same migrated store described
  under [Upgrade path](#upgrade-path).
- **`gitlayers status`** — read-only summary of the running server: the
  server version, then per project the registered path, state
  (`active`/`stale`/`pinned`), branch rows with last-seen times, the
  latest pipeline run (state, created/finished times, error message) and
  the unresolved comment count; `--json` for the raw payload
  ([details](#gitlayers-status)).
- **Logging** — one `log/slog` JSON handler on stderr for the whole
  process, tiered by `--log-level debug|info|warn|error` with
  `GITLAYERS_LOG` as the fallback (an explicit flag wins)
  ([Logging](#logging)).
- **Expected, not a bug:** pipeline runs failed with
  `errored: interrupted by server restart` are the mark of a previously
  crashed run, repaired on boot — see
  [Orphaned runs after a crash](#orphaned-runs-after-a-crash).

### Security model

- **Local-only by default.** The server binds `127.0.0.1:55492`
  (`--addr`/`-a`, falling back to config `[server] addr`). The root server
  refuses a non-loopback `--addr` at startup unless `--allow-remote` is
  passed — the local server has no authentication, so a non-loopback bind
  exposes repo diffs and review fixes to anyone who can reach the address.
  With `--allow-remote` the server starts but prints a warning. Wildcard
  binds (`:55492`, `0.0.0.0`) and hostnames that resolve to any
  non-loopback address count as non-loopback.
- **Host/Origin pinning.** Every served request (root CLI server and the
  MCP-embedded server alike) passes a guard derived from the address the
  listener actually bound:
  - **Host** (every request) must name the bound `host:port` or the
    `localhost` alias — the DNS-rebinding defense; a page that points an
    attacker hostname at 127.0.0.1 carries the wrong `Host` and is rejected
    with `403` before routing. A missing `Host` header is rejected too.
  - **Origin/Referer** (POST/PATCH/PUT/DELETE only) must, when present,
    name this server over `http` — the cross-origin defense. Headerless
    clients (`curl`, the CLI, the MCP client) send neither header and stay
    allowed; a `null` origin, non-http scheme or other-host value fails
    closed.
  The port is exact: `http://localhost:<port>` and the bound spelling work,
  other aliases do not. Because the allowed set comes from the *bound*
  listener address, `--allow-remote` lifts the bind refusal but not the
  pinning — a client reaching the server under some other hostname or IP
  still gets `403`. Reaching a remote machine's server through a tunnel
  that preserves `localhost` (e.g. `ssh -L`) keeps working.
- **No secrets.** The database stores review data only: projects,
  branches, sessions, comments, events, explanations, pipeline runs,
  summaries and diagrams. Config files carry harness names and model ids,
  never API keys; harness authentication lives in the harness CLIs' own
  configuration (`agy`, `codex`, `opencode`), which the pipeline merely
  invokes.
- **No execution exceptions for review agents.** The prompt-level policy
  bans commands outright: reporting runs through the `ACP adapter`
  MCP server the run stages into the harness, whose `add`/`del` tools
  write only the run's `output/result.jsonl`. Semantic validation of rows
  happens at fold time (forged evidence ids and invented paths surface as
  diagnostics and never enter published artifacts); `inputs/` stays
  read-only. `codex` keeps `-s read-only`
  and reports on stdout instead — no workspace-write exception exists.

### Crash playbook

| Event | What happens | What to do |
| --- | --- | --- |
| Server killed outright (`SIGKILL`, power loss) | run rows stay `running`; the OS releases the database lock at process death | nothing — the next boot repairs the rows to `errored: interrupted by server restart` before serving, re-runs the sweep/prune boot hooks, and takes the lock; retry the run from the UI |
| A pass fails with "no rows for this pass … the agent appended nothing" | the harness returned but appended no WAL rows (model behavior, soft-denied tools, or an MCP connection failure — the harness transcript has the detail) | rerun with `GITLAYERS_PASS_LOGS=1` (streams every pass's harness stdout to stderr) and `GITLAYERS_KEEP_RUN=1` (keeps the run's `inputs/`, `output/`, `.agents/` for inspection); the UI run view carries the same pass logs |
| Graceful stop (SIGINT/SIGTERM, `gitlayers stop`) | pipelines canceled first (each harness process group dies), in-flight HTTP drains with a 5s deadline, pipeline goroutines record their terminal run rows, the store closes with a WAL checkpoint, the pid entry is removed last | see [Graceful shutdown](#graceful-shutdown) |
| Second signal during shutdown | immediate exit (exit code `128 + <signal>`); whatever the graceful sequence had not finished is finished by the next boot's repair hooks | nothing |
| `gitlayers stop` | SIGTERMs every live pid entry, waits for each graceful sequence, resorts to SIGKILL only when one hangs | see [PID File](#pid-file) |

## Static Assets

By default, web UI is embedded from:

```txt
internal/server/web
```

For development, override static root:

```sh
WEB_UI_ROOT=/path/to/web/root ./gitlayers /path/to/repo
```

## Safety Boundaries

`gitlayers`:

- reads Git metadata/diffs
- does not initialize repos
- does not commit
- does not stage files
- does not run agents directly
- does not call remote AI APIs
- binds localhost unless configured otherwise

Agent behavior happens outside this binary. MCP only passes review requests/results.

## PID File

Server PID file location:

```txt
~/.local/share/gitlayers/server.pid
```

Format: one entry per line (`<pid> <addr>`).

```txt
12345 127.0.0.1:55492
12346 127.0.0.1:55492
```

Each `gitlayers` server process appends its PID on start. On exit — including the graceful SIGINT/SIGTERM sequence — it removes its own entry; other entries are left alone. If the file becomes empty, it is deleted.

`gitlayers stop` reads all entries, skips stale ones, and SIGTERMs the live servers. It then waits for each server's graceful sequence to finish (pipeline kill, HTTP drain, store checkpoint — up to 15s) before reporting `stopped`, resorting to SIGKILL only then, and clears the file only when no live entry remains.

## Troubleshooting

### `listen on 127.0.0.1:55492` fails

Another server may already be running. Current CLI tries to join it by registering repo. If join also fails, use different address:

```sh
./gitlayers --addr 127.0.0.1:6000 /path/to/repo
```

### Non-Git directory error

Path must already be Git repo:

```sh
git -C /path/to/repo rev-parse --show-toplevel
```

If this fails, fix repo outside `gitlayers`.

### No diff shown

Check current mode:

- Working tree (default): needs working tree changes vs `HEAD`.
- `--base` range (e.g. `main...HEAD`): the range must exist and differ — a
  clean working tree is fine, the diff comes from the refs.
- Staged (sessions API): needs staged changes.
- Refs (sessions API): both refs must exist and differ.

### Comments missing after restart

Check you restarted against the same database — `--db`, config `[db].path`,
and `GITLAYERS_DB` must all point at the same file. A `:memory:` database
intentionally keeps nothing beyond the running process.

### MCP cannot connect

Make sure address matches:

```sh
./gitlayers mcp --addr 127.0.0.1:55492
```

If MCP starts its embedded HTTP server itself, it uses the same address
value. If a foreign process holds the address, `gitlayers mcp` refuses to
start its tools with an `address ... is in use by a non-gitlayers server`
error — stop that process or pick another address.

### `database in use` error

The review database is single-owner: a running server holds the
`<db>.lock` `flock`, and `sweep`/`prune`/`doctor`/a second server fail
fast with `database in use by another gitlayers process (pid …)` while it
runs. Stop the server (`gitlayers stop`) or join it
(`gitlayers -a <addr> <repo>`); see [Single-owner lock](#single-owner-lock).

### Nothing generated — empty diff

An empty review scope never starts the AI passes: the CLI prints
`no differences to review — skipping the AI pipeline` and records a
`ready` run row (a finished run with no pass output, not an error). Make
working-tree changes, or review a `--base` range
(e.g. `--base main...HEAD`) that differs.

### `Stale` badge on a review

The top of the sidebar (the header on phones) and the comments page show an
orange `Stale` badge when the
session's output no longer matches the project's live state — hover for
the reason:

- `diff_changed` — the live diff changed since the review; line anchors
  may be off.
- `superseded` — a newer review exists for this project; work from that
  one.

Stale is honest labeling, not deletion: comments stay readable and
resolved stays resolved. The same verdict rides the MCP
`get_review_result`/`get_feedback` payloads (`stale`/`staleReason`).

### Pipeline stream shows disconnected

`GET .../change-stack/pipeline/stream` only exists while a run is active;
the server closes it right after the terminal event, and the UI falls back
to its normal 2-second polling on any stream error. A closed/disconnected
stream between runs is the designed state, not a failure — see
[Pipeline status stream (SSE)](#pipeline-status-stream-sse).

## Development Checklist

Before changing code:

```sh
git status --short
```

After Go changes:

```sh
gofmt -w <changed-go-files>
GOCACHE=/private/tmp/gitlayers-gocache go test ./...
GOCACHE=/private/tmp/gitlayers-gocache go vet ./...
```

Before release/build:

```sh
GOCACHE=/private/tmp/gitlayers-gocache go build .
```

## Addresses

Pages live at real paths. The `#` part of an address names a line to jump to,
for example `/project/<id>/files?file=main.go#L12`. Links in the older
`#/project/…` form are redirected.

The layer toolbar collapses or expands a layer's test files and its other files
separately. A file header shows a flask icon when every changed line in that file is a test.
