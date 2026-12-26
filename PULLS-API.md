# Pull Requests API Contract

Backend contract for browsing accessible GitHub pull requests and opening a PR
as an isolated local review project. Implemented in `internal/server/pulls*.go`.

## Registration

Required integration in `internal/server/server.go` (`routes()`), before `/`:

```go
s.registerPullRoutes()
```

`registerPullRoutes()` is idempotent per `*Server` (safe if called twice).
Everything else in this contract works through the existing change-stack,
layer, file, session, and review-canvas endpoints; no virtual-project rewrite
of existing handlers is required.

Optional integration (read-only safety): in `projectApplySuggestion`, before
writing files:

```go
if s.isPullProject(projectID) {
    writeError(w, http.StatusConflict, errors.New("pull request projects are read-only; changes cannot be applied locally"))
    return
}
```

PR projects are normal pinned project rows backed by a read-only snapshot of
the remote diff (no git repository). Existing `project(...)`, `stackFor(...)`,
`reviewCanvas`, layer endpoints, sessions, hunk decisions, and feedback work
unchanged; they read the stored diff instead of git.

## Accepted input URLs

`url` accepts:

- `https://github.com/OWNER/REPO/pulls` (scheme optional; trailing slash ok)
- `https://github.com/OWNER/REPO/stacks`
- `https://github.com/OWNER/REPO/pull/NUMBER` (trailing `/files`, `/commits`, etc. accepted)

Only `github.com` is accepted. Other hosts, non-numeric PR numbers, path
traversal, and malformed URLs return `400`.

## Endpoints

### `POST /api/pulls/resolve`

Body:

```json
{ "url": "https://github.com/owner/repo/stacks", "state": "open", "page": 1, "perPage": 100 }
```

- `state`: optional, `open` (default) | `closed` | `all`; used for repo views.
- `page`, `perPage`: optional pagination for repo views (default 1 / 100, max 100).

Response `200` (common shape; collection fields are arrays and serialize as
`[]` when empty):

```json
{
  "kind": "pulls | stacks | pull",
  "target": { "kind": "pulls|stacks|pull", "host": "github.com", "owner": "o", "repo": "r", "number": 42, "url": "https://github.com/o/r/pull/42" },
  "provider": "gh | api",
  "pullRequests": [PullSummary],
  "stacks": [PullStack],
  "inferredChains": [InferredChain],
  "stackSupport": { "status": "supported | unsupported | unavailable", "reason": "", "httpStatus": 0, "apiVersion": "2026-03-10" },
  "pull": PullDetail,
  "stack": PullStack,
  "stackMembership": StackMembership,
  "inferredChain": InferredChain,
  "pagination": { "page": 1, "perPage": 100 },
  "notices": ["..."]
}
```

- `kind == "pulls"` / `"stacks"`: repo view. `pullRequests` are the accessible
  PRs; `stacks` are **actual GitHub stack objects** (`kind: "github_stack"`,
  `source: "github"`); `inferredChains` are branch-ref **inferences**
  (`kind: "inferred_chain"`, `source: "inferred"`, `confirmed: false`,
  `reason` explaining the inference). Official stack members are excluded
  from inferred chains when stacks data answered.
- `kind == "stacks"` never presents inferred chains as GitHub stacks. If the
  stacks API is unsupported/unavailable, returns `200` with `stacks: []`,
  `stackSupport.status` explaining why, and inferred chains clearly labelled
  as inferred. Auth/repo-listing failures still return the appropriate error.
- `kind == "pull"`: `pull` includes description (`description`, markdown body),
  metadata, and `commits[]` (up to 10 pages of 100). `stackMembership`
  distinguishes actual GitHub stack membership from absence/unsupported
  metadata. `stack` is the full actual GitHub stack when membership is
  `github_stack`; `inferredChain` is populated only when the PR is not in an
  actual stack.

### `POST /api/pulls/open`

Body: `{ "url": "https://github.com/o/r/pull/42" }` (PR URL only).

Explicit user action. Fetches PR metadata/commits/diff, stores the remote diff
as an immutable snapshot, registers it as a pinned project, and creates (or
reuses, when diff is unchanged) a review session.

Response `200`:

```json
{
  "project": Project,
  "session": Session,
  "pull": PullDetail,
  "stack": PullStack,
  "stackMembership": StackMembership,
  "stackSupport": StackSupport,
  "provider": "gh | api",
  "local": {
    "isolated": true,
    "synthetic": false,
    "reusedCheckout": false,
    "reusedSession": false,
    "workspacePath": "/.../.cache/letsreview/pulls/github.com/o/r-pr-42",
    "branch": "pull-42",
    "remoteDiffBytes": 1234,
    "remoteDiffHash": "sha256-hex"
  },
  "warnings": ["..."],
  "notices": ["..."]
}
```

- The snapshot lives under `<UserCacheDir>/letsreview/pulls` (or
  `LETSREVIEW_PULLS_DIR`, or test option `WithPullWorkspaceRoot`). The user's
  repositories are never touched.
- The workspace holds only `.letsreview/pull.json` (manifest) and
  `.letsreview/pull.diff` (GitHub's diff, byte for byte). No git repository is
  created or read there. Stack, session, pipeline, and live-diff reads all
  serve the stored diff.
- Reuse requires the stored bytes to equal the newly fetched remote diff. Any
  mismatch rebuilds the snapshot. A stored diff whose bytes no longer hash to
  the manifest's `storedDiffHash` is never served; reopening the PR rebuilds it.
- Comments are published against the manifest's target repository and fetched
  head SHA. A snapshot whose head is no longer the live PR head is rejected.
- Limitations are reported in `warnings` (the snapshot lacks unrelated
  repository files and full file context; pipeline runs see only changed-file
  hunk content); stack lookup degradation is reported in `notices` and
  `stackSupport`.
- Existing product endpoints for the returned project/session work as usual:
  `GET /api/projects/{projectID}/change-stack/...`,
  `GET .../sessions/{id}/hunks`, decisions, questions, feedback.

### `GET /api/pulls/project/{projectID}`

Returns the stored pull request manifest for a PR-backed project without
network access:

```json
{ "projectId": "...", "provider": "gh | api", "target": PullTarget, "pull": PullDetail,
  "stack": PullStack, "stackMembership": StackMembership, "stackSupport": StackSupport,
  "fetchedAt": "...", "remoteDiffHash": "...", "storedDiffHash": "...",
  "branch": "pull-42", "warnings": ["..."] }
```

Non-PR project returns `404` (`{ "error": "...", "code": "not_pull_project" }`).

### `PATCH /api/pulls/description`

Writes a pull request description to GitHub. Request:

```json
{ "url": "https://github.com/{owner}/{repo}/pull/{number}",
  "body": "new markdown", "expectedBody": "markdown last loaded" }
```

The server reads the current body first and writes only when it still equals
`expectedBody`. Otherwise it returns `409` (`code: "conflict"`) with GitHub's
current text in `body`, and nothing is written. Bodies over 65536 characters
are rejected with `422`. Success returns `{ "body": "..." }`, and saved
manifests for the same PR are refreshed. The read-then-write is not atomic
against concurrent GitHub edits; the `409` check covers the usual race.

### `POST /api/pulls/conversation` and `GET /api/pulls/project/{projectID}/conversation`

Read-only. Returns the PR conversation: issue comments, submitted reviews and
inline review comments. The POST takes `{ "url": "https://github.com/{owner}/{repo}/pull/{number}" }`;
the project GET uses the saved target, so the client sends no URL.

```json
{ "number": 7, "url": "https://github.com/acme/widget/pull/7",
  "comments": [{ "id": 1, "author": {"login": "..."}, "body": "...", "url": "...",
                 "createdAt": "...", "updatedAt": "..." }],
  "reviews": [{ "id": 10, "author": {...}, "state": "APPROVED | CHANGES_REQUESTED | COMMENTED | DISMISSED",
                "body": "", "url": "...", "submittedAt": "...", "commitSha": "..." }],
  "reviewComments": [{ "id": 20, "reviewId": 10, "author": {...}, "body": "...", "path": "a.go",
                       "line": 3, "startLine": 2, "originalLine": 3, "side": "RIGHT",
                       "startSide": "RIGHT", "commitSha": "...", "inReplyToId": 19,
                       "url": "...", "createdAt": "...", "updatedAt": "..." }],
  "notices": ["..."] }
```

- Lists are ordered oldest first. Replies are linked by `inReplyToId`; the
  client groups them into threads.
- `line` is omitted when GitHub no longer maps the comment to the diff
  (outdated); `originalLine` keeps the original anchor.
- Each list reads up to 10 pages of 100 items. When a list reaches that cap,
  `notices` says it is truncated.
- Any GitHub failure fails the whole read (no partial conversation). Error
  codes match the other pull endpoints; a non-PR URL returns `400` and a
  non-PR project returns `404` (`not_pull_project`) without calling GitHub.
- Nothing is cached in the saved manifest and nothing is written to GitHub.

## Provider selection (read-only requests only)

No GitHub request is made at startup, registration, or polling. Requests are
made only for the explicit resolve/open endpoints, the description write, and
the conversation read (each only via the chosen provider). Tests inject fakes;
no live requests in tests.

- Default: `gh api` (uses existing `gh` auth; `--hostname github.com`).
- `LETSREVIEW_GITHUB_SOURCE=api` (also `env`/`token`): GitHub REST API using
  `GH_TOKEN` then `GITHUB_TOKEN`; optional `GITHUB_API_URL` base override.
- If `gh` is not installed and a token env var is present, falls back to API.
- API requests send `X-GitHub-Api-Version: 2026-03-10`.
- Stacks via REST `GET /repos/{owner}/{repo}/stacks` (and `/stacks/{number}`);
  PR `stack` metadata from the versioned PR resource. A missing PR `stack`
  field is reported as `stackMembership.status = "unsupported"`; `null` is
  `"not_in_stack"`; object is `"github_stack"`.

## Stack status semantics

- `StackSupport.status`: `supported` (GitHub answered), `unsupported` (stacks
  endpoint/feature unavailable/disabled, e.g. 404/422 or explicit feature
  message), `unavailable` (auth/network/rate-limit/5xx; reason included).
- `StackMembership.status`: `github_stack`, `not_in_stack`, `unsupported`,
  `unavailable`.
- `PullStack.kind = "github_stack"` and `source = "github"`.
- `InferredChain.kind = "inferred_chain"`, `source = "inferred"`,
  `confirmed = false`, with `reason` explaining inference from
  `baseRef == another PR's headRef` in the same repository (cross-fork and
  ambiguous/branching relations are not inferred).

## Test seams (new code only, package `server`)

- `WithPullProvider(PullProvider)` — inject mocked provider.
- `WithPullWorkspaceRoot(path)` — isolated workspace for tests.
- `LETSREVIEW_PULLS_DIR` env override for workspace.

## Errors

JSON `{ "error": "...", "code": "..." }` with HTTP status mapped from provider
(400 validation/URL, 401 auth, 403 forbidden, 404 not found, 409 read-only,
422 validation/unsupported diff, 429 rate limit, 502 upstream, 503 gh missing,
413 response/diff too large, 500 local workspace failure).
