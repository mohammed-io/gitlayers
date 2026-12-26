# GitHub PR Inline Comment Delivery API

Contract for posting selected reviewer feedback comments as inline review
comments on an existing GitHub pull request. This is a **human-triggered,
explicit action only**: nothing is posted when a session is created, feedback
is added, or a local review is submitted. No background task ever posts to
GitHub.

Base path is the existing project/session scope:

```
POST /api/projects/{projectID}/sessions/{id}/github/pr-comments
```

## Request

```json
{
  "pr": "123",
  "commentIds": ["8f3c1a2b4d5e6f70", "a1b2c3d4"],
  "transport": "gh",
  "sides": { "a1b2c3d4": "LEFT" }
}
```

- `pr` (required): pull request number (`123` or `"123"`) or a GitHub pull
  request URL (`https://github.com/owner/repo/pull/123`). URL fragments and
  sub-paths (`/files`, `?w=1`) are ignored.
- `commentIds` (optional): array of session feedback comment ids to post.
  When omitted or empty, every **unresolved human** feedback comment in the
  session is selected. Duplicate ids are deduplicated in first-seen order.
  An id that is not a human comment of this session returns `404`.
  Resolved ids explicitly listed are skipped with `reason: "resolved"`.
- `transport` (optional): `"gh"` (default) uses the GitHub CLI (`gh api`)
  with the user's existing `gh` authentication. `"api"` uses the GitHub REST
  API with `GITHUB_TOKEN` (fallback `GH_TOKEN`) read from the server process
  environment. Tokens are never stored in the database, never returned in
  responses, and never written to logs. Any other value is `400`.
- `sides` (optional): map of `commentId -> "LEFT" | "RIGHT"`. Overrides side
  inference for a comment. Normally omit it: the server resolves the side
  from the comment's line range against the PR diff.

## Pre-flight verification (no comments posted on failure)

All selected unresolved comments are validated **before** any comment is
sent. A pre-flight failure returns a non-2xx response and posts nothing.

1. **Local repo**: the project's repository `origin` remote must parse to a
   GitHub `owner/repo`.
2. **PR repo**: the PR's base repository (`base.repo.full_name`) must match
   the local `origin` repository. A PR URL in `pr` must also name that same
   repository. Forks are supported only when the PR targets the local
   repository (the base repo).
3. **PR state**: the PR must be open and not merged.
4. **Commit**: local `HEAD` (`git rev-parse HEAD`) must equal the PR's
   `head.sha`. The PR is fetched at the requested number; comments are
   posted with `commit_id = head.sha`.
5. **Coordinates**: the PR's changed files/patches are fetched. Each
   comment's file must be in the PR diff and have a textual patch. Its
   normalized line range (both `startLine` and `endLine`; a missing/zero end
   or start collapses to the other value) must exist entirely inside one
   diff hunk on a resolvable side.
   - Default side inference: use `RIGHT` (new-side line numbers) when the
     range exists on the new side, otherwise `LEFT` (old-side line numbers,
     used for deleted lines / deleted files).
   - `sides[commentId]` forces `LEFT` or `RIGHT`.
   - A renamed file is addressed by its new PR filename even when the
     comment's stored path is the previous filename.
   - Multi-line ranges (normalized `start <= end`) are sent to GitHub with
     `start_line`, `start_side`, `line`, and `side`. Single-line ranges omit
     `start_line`/`start_side`.
   - Deletion-only ranges are sent with `side: "LEFT"` (and
     `start_side: "LEFT"` when multi-line), using old-side line numbers.

## Posted body and attribution

Each posted comment body is the trimmed reviewer feedback followed by the
exact attribution line and a hidden dedup marker:

```
<trimmed reviewer comment>

comment by letsreview

<!-- letsreview:delivery:<dedupKey> -->
```

The literal string `comment by letsreview` is always present exactly as its
own visible paragraph. If the reviewer's text already contains that exact
string, the visible attribution is not duplicated; the hidden marker is
still appended.

## Deduplication and retries

Deduplication is persistent in the server's SQLite database and also
encoded in the posted body's hidden marker. The dedup key is derived from:

- session id and comment id
- PR repository, PR number, and `head.sha` commit id
- GitHub path, side, start line, line, and the reviewer body text

Retrying the same request (or clicking again after a partial failure):

- A comment already posted with the same key is returned as
  `status: "already_posted"` with its original `githubCommentId`/`url`;
  nothing is posted again.
- A comment currently being delivered (a concurrent/recent `pending`
  claim) is returned as `status: "in_progress"` and not posted again.
- A previously failed delivery is retried.
- Editing the comment body or anchor changes the key, so the edited
  version can be posted as a new comment (the old GitHub comment is not
  edited or deleted).

Pending claims older than 2 minutes are treated as abandoned and may be
retried.

## Success response (`200`)

The request is accepted once pre-flight passes. Per-comment delivery
failures do not change the HTTP status; inspect `status` and `results`.

```json
{
  "status": "posted",
  "transport": "gh",
  "pr": {
    "number": 123,
    "url": "https://github.com/acme/widgets/pull/123",
    "owner": "acme",
    "repo": "widgets",
    "fullName": "acme/widgets",
    "headSha": "9f1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c",
    "state": "open"
  },
  "commitId": "9f1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c",
  "results": [
    {
      "commentId": "8f3c1a2b4d5e6f70",
      "status": "posted",
      "filePath": "src/auth.ts",
      "side": "RIGHT",
      "line": 14,
      "startLine": 12,
      "startSide": "RIGHT",
      "githubCommentId": "1987654321",
      "url": "https://github.com/acme/widgets/pull/123#discussion_r1987654321"
    },
    {
      "commentId": "a1b2c3d4",
      "status": "already_posted",
      "filePath": "src/old.ts",
      "side": "LEFT",
      "line": 8,
      "githubCommentId": "1987654000",
      "url": "https://github.com/acme/widgets/pull/123#discussion_r1987654000"
    },
    {
      "commentId": "deadbeef",
      "status": "failed",
      "filePath": "src/auth.ts",
      "side": "RIGHT",
      "line": 20,
      "error": "GitHub rejected the comment: pull request review thread line could not be resolved"
    },
    {
      "commentId": "cafebabe",
      "status": "skipped",
      "reason": "resolved",
      "filePath": "src/auth.ts"
    }
  ],
  "counts": {
    "posted": 1,
    "alreadyPosted": 1,
    "skipped": 1,
    "failed": 1,
    "inProgress": 0
  }
}
```

`results[]` keeps the selected comment order (first-seen request order, or
session feedback order for the default selection).

Top-level `status`:

- `posted`: at least one comment was posted, none failed or are in progress.
- `up_to_date`: nothing was posted and none failed (all results are
  `already_posted` or `skipped`).
- `partial`: some comments were posted and some failed or are in progress.
- `failed`: nothing was posted and at least one failed or is in progress.
- `nothing_to_post`: no comments were selected (e.g. default selection and
  the session has no unresolved human feedback); `results` is `[]`, `pr` is
  `null`, `commitId` is `""`. No GitHub request is made in this case.

`result.status` is one of `posted`, `already_posted`, `skipped`, `failed`,
`in_progress`. `result.error` is a sanitized message (never a token).

## Error responses

All errors are JSON `{ "error": "...", "code": "..." }` with optional
additional fields noted below. Error messages are safe to display and never
contain tokens or raw request headers.

| HTTP | `code` | When |
| --- | --- | --- |
| 400 | `invalid_request` | malformed JSON, missing/invalid `pr`, unknown `transport`, invalid `sides` value |
| 404 | `project_not_found` | unknown project |
| 404 | `session_not_found` | session does not belong to project |
| 404 | `comment_not_found` | explicit `commentIds` contains unknown/foreign comment; response includes `commentId` |
| 409 | `pr_verification_failed` | repo mismatch, unreadable local remote, PR not open/merged, commit mismatch, or missing local HEAD; response includes `reason`: `local_repo_unavailable`, `repo_mismatch`, `pr_not_open`, `commit_mismatch`, `head_commit_unavailable` and optional `details` |
| 422 | `invalid_coordinates` | one or more comments cannot be anchored in the PR diff; no comments are posted; response includes `errors`: array of `{commentId, filePath, startLine, endLine, reason}` where `reason` is `invalid_range`, `file_not_in_pr`, `file_patch_unavailable`, `line_not_in_diff`, or `range_spans_hunks` |
| 502 | `github_unavailable` | fetching PR metadata or changed files failed (network, auth, PR not found, API/CLI error); message is sanitized |
| 503 | `transport_unavailable` | `transport: "api"` without `GITHUB_TOKEN`/`GH_TOKEN` (`reason: "token_missing"`), or `transport: "gh"` when `gh` is not installed (`reason: "gh_not_found"`) |
| 500 | `internal_error` | local database/storage failure |

Example `409`:

```json
{
  "error": "local HEAD does not match the pull request head commit",
  "code": "pr_verification_failed",
  "reason": "commit_mismatch",
  "details": {
    "localHead": "aaaa...",
    "prHead": "bbbb..."
  }
}
```

Example `422`:

```json
{
  "error": "one or more comments cannot be anchored in the pull request diff",
  "code": "invalid_coordinates",
  "errors": [
    {
      "commentId": "8f3c1a2b4d5e6f70",
      "filePath": "src/auth.ts",
      "startLine": 900,
      "endLine": 901,
      "reason": "line_not_in_diff"
    }
  ]
}
```

## UI integration flow

1. User reviews locally and decides to publish to GitHub; this is always an
   explicit click/confirmation. Never call the endpoint automatically.
2. Call `POST .../github/pr-comments` with `pr` (number or URL) and either
   selected unresolved feedback ids or no `commentIds` for all unresolved.
3. On `400/404/409/422/502/503` show the `error` message; for
   `invalid_coordinates`, show per-comment `errors[]` reasons. Nothing was
   posted.
4. On `200`, show `status`, per-result `status`/`url`/`error`, and counts.
   A `partial`/`failed` response can be retried with the same request:
   already posted comments are deduplicated (`already_posted`), failed ones
   are attempted again.
