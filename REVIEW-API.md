# Review Canvas API Contract

Frontend integration contract for incremental hunk review (human decisions,
progress, hunk risks/explanations, hunk questions, test evidence and feedback
verification). All endpoints are project- and session-scoped and require an
existing review session (`POST /api/projects/{projectID}/sessions`).

The backend is the source of truth. Reviewers can leave and return to a
session without losing decisions, questions, feedback, evidence or
verification state.

## Human-only rule

Hunk decisions and feedback verification are **human decisions made through
the web UI**. They are exposed only through the HTTP endpoints below; there is
deliberately no MCP tool for setting a decision, resolving a hunk, or
verifying/reopening feedback. Agents report work (answers and evidence) through
the existing MCP tools (`get_pending_events`, `submit_explanation`,
`get_feedback`, `mark_feedback_applied`).

## Hunks

A hunk is derived deterministically from the session's stored unified diff.
Its `id` is a stable content-addressed key (16 hex chars of sha256 over file
path, hunk header and hunk lines), so a changed hunk becomes a new hunk while
an untouched hunk keeps its decision. Hunk order is file order then diff order.

`GET /api/projects/{projectID}/sessions/{id}/hunks`

```json
{
  "sessionId": "…",
  "diffHash": "…",
  "progress": { "…": "ReviewProgress, see below" },
  "hunks": [
    {
      "id": "8f3c1a2b4d5e6f70",
      "filePath": "src/auth/passkeys.ts",
      "header": "@@ -12,7 +12,9 @@ verify()",
      "oldStart": 12,
      "oldLines": 7,
      "newStart": 12,
      "newLines": 9,
      "startLine": 12,
      "endLine": 20,
      "added": 4,
      "deleted": 2,
      "layerId": 1,
      "layerTitle": "Sign in with passkeys",
      "layerDescription": "…",
      "fileSummary": "Adds passkey challenge verification.",
      "explanation": "Adds challenge verification before session creation.",
      "explanationSource": "hunk-summary",
      "risk": "high",
      "requiresAttention": true,
      "risks": [
        {
          "kind": "finding",
          "severity": "high",
          "title": "Challenge is not bound to the session",
          "detail": "…",
          "evidence": ["security", "auth"],
          "refId": "REV-1"
        }
      ],
      "decision": null,
      "questions": [],
      "feedback": []
    }
  ]
}
```

Field notes:

- `startLine`/`endLine` are the new-side anchor range used when a hunk comment
  or question is created. Deletion-only hunks collapse to the insertion point
  (`startLine == endLine`).
- `layerId`, `layerTitle`, `layerDescription`, `fileSummary`, `explanation`,
  `explanationSource` are optional enrichment from the latest pipeline
  artifacts for the session's diff. `explanation` is hunk-specific (from
  describe hunk summaries); `explanationSource` is `hunk-summary` or empty.
  Use `fileSummary` and `layerDescription` as surrounding context, never as a
  per-hunk claim.
- `risk` is `critical | high | medium | low | none`. It is the strongest
  normalized risk from `risks`; `requiresAttention` is true only when one of
  the hunk's `risks` carries a `question`, whatever its severity.
- `risks[].kind` is `finding | security | attention`.
  `risks[].severity` is `critical | high | medium | low`.
  `refId` names the finding/concern id when one exists. `question` is set only
  when a person has to decide, on the hunk the question is about. Evidence is copied from
  the source (finding labels, security evidence), never invented.
- `decision` is `null` or
  `{ "hunkId": "…", "decision": "approve" | "reject", "commentId": "…"?, "createdAt": "…", "updatedAt": "…" }`.
- `questions` is `[]` or
  `[{ "id": "…", "body": "Why …?", "status": "open" | "answered", "askedAt": "…", "answer": { "explanationId": "…", "body": "…", "answeredAt": "…" }? }]`.
  Question ids are the existing explanation-request ids; answers are existing
  explanations, so the existing event/MCP path is reused.
- `feedback` is the human feedback comments overlapping this hunk (same shape
  as session feedback below, including verification fields).

## Progress

`GET /api/projects/{projectID}/sessions/{id}/progress` returns only the
`ReviewProgress` object (the same object is embedded in the hunks and mutation
responses):

```json
{
  "sessionId": "…",
  "totalFiles": 2,
  "totalHunks": 5,
  "decided": 2,
  "approved": 1,
  "rejected": 1,
  "undecided": 3,
  "percent": 40,
  "attentionTotal": 2,
  "attentionDecided": 1,
  "questionsTotal": 1,
  "openQuestions": 1,
  "commentsTotal": 2,
  "unresolvedComments": 1,
  "sentComments": 2,
  "appliedFeedback": 1,
  "pendingVerification": 1,
  "verifiedFeedback": 0,
  "reopenedFeedback": 0,
  "perFile": [
    { "filePath": "src/auth/passkeys.ts", "totalHunks": 3, "decided": 1, "approved": 1, "rejected": 0 }
  ]
}
```

- `percent` is `round(decided * 100 / totalHunks)`, or `0` when there are no
  hunks.
- `attentionDecided` counts decided hunks that have `requiresAttention`.
- `appliedFeedback` counts human comments with an agent apply record;
  `pendingVerification` counts applied comments with `verification:"pending"`;
  `verifiedFeedback`/`reopenedFeedback` count the corresponding states.
- Counts always reflect stored state, so reopening the browser restores exact
  progress.

## Record / clear a human hunk decision

`PUT /api/projects/{projectID}/sessions/{id}/hunks/{hunkID}/decision`

```json
{ "decision": "approve", "comment": "optional feedback for a rejected hunk" }
```

- `decision` is required: `approve` or `reject`.
- `comment` is optional. When non-empty it creates (or updates the comment
  previously linked to this hunk decision) a human feedback comment anchored
  to the hunk's `startLine..endLine`. A decision without a comment does not
  create feedback.
- Upsert semantics; switching `approve` ↔ `reject` keeps one decision row.
- Returns `200`:

```json
{
  "status": "recorded",
  "hunkId": "8f3c1a2b4d5e6f70",
  "decision": { "hunkId": "…", "decision": "reject", "commentId": "…", "createdAt": "…", "updatedAt": "…" },
  "comment": { "…": "Feedback or null" },
  "progress": { "…": "ReviewProgress" }
}
```

Unknown session/project/hunk returns `404`; an invalid decision returns `400`.

`DELETE /api/projects/{projectID}/sessions/{id}/hunks/{hunkID}/decision`

Clears the hunk decision (undo). Any linked feedback comment is left in place
(human feedback history is never silently deleted). Returns:

```json
{ "status": "cleared", "hunkId": "…", "decision": null, "progress": { "…": "ReviewProgress" } }
```

## Hunk questions and agent answers

`POST /api/projects/{projectID}/sessions/{id}/hunks/{hunkID}/questions`

```json
{ "question": "Why is the challenge checked twice?" }
```

Creates an explanation request anchored to the hunk and publishes the usual
`explanation_requested` event, so the agent sees it via `get_pending_events`
(`explanationRequest` now includes optional `hunkId` and `question`). Returns
`201`:

```json
{
  "question": { "id": "…", "body": "…", "status": "open", "askedAt": "…" },
  "progress": { "…": "ReviewProgress" }
}
```

The agent answers with the existing `submit_explanation` tool (optionally
passing `requestId` from the event to answer a specific question). The server
also accepts `POST …/sessions/{id}/explanations` with optional
`"requestId": "<question id>"` (and the usual `filePath`, `startLine`,
`endLine`, `body`). The answer is stored as an ordinary explanation and the
question becomes `answered` with `answer` populated.

Existing request/explanation endpoints now also expose optional `hunkId`,
`question`, and `requestId` fields.

## Test evidence and feedback verification

### Agent applies feedback with test evidence

Existing `POST /api/projects/{projectID}/sessions/{id}/feedback/{feedbackID}/applied`
is extended with optional `testEvidence`:

```json
{ "note": "Added the missing guard", "testEvidence": "go test ./internal/auth/... — PASS (3 tests)" }
```

Applying records `appliedAt`, `appliedNote`, `testEvidence`, sets the comment
`verification` to `pending` (and resolves it), and publishes `feedback_applied`
with `testEvidence`. The MCP `mark_feedback_applied` tool gains the matching
optional `testEvidence` argument and still returns `status:"applied"`.

### Human verifies or reopens applied feedback

`POST /api/projects/{projectID}/sessions/{id}/feedback/{feedbackID}/verify`

```json
{ "status": "verified", "note": "Fix matches the comment; tests pass" }
```

- `status` is required: `verified` or `reopened`; `note` is optional.
- Only feedback that has been applied by the agent can be verified (`409`
  otherwise). Unknown feedback returns `404`.
- `verified`: keeps the comment resolved, sets `verification:"verified"` and
  `verifiedAt`, records `verificationNote`, publishes `feedback_verified`.
- `reopened`: reopens the comment (`resolved:false`), sets
  `verification:"reopened"`, clears `verifiedAt`, records `verificationNote`,
  publishes `feedback_verified`. Because it is unresolved and still sent, it
  reappears in the agent's `get_feedback` queue with its previous
  `appliedNote`/`testEvidence`/`verificationNote` for context.
- Returns `200`:

```json
{
  "status": "verified",
  "commentId": "…",
  "resolved": true,
  "verification": "verified",
  "verificationNote": "…",
  "verifiedAt": "…",
  "progress": { "…": "ReviewProgress" }
}
```

### Feedback wire fields

Session feedback (`GET …/sessions/{id}` and catalog `feedback[]`) and applied
feedback (`GET …/feedback/applied`) include optional fields:

- `appliedAt`, `appliedNote`, `testEvidence`
- `verification`: `"" | "pending" | "verified" | "reopened"`
- `verificationNote`, `verifiedAt`

`GET …/feedback/applied` keeps its existing `{commentId, note, seq, appliedAt}`
entries and adds `testEvidence` plus the comment's current verification fields.
`GET …/feedback/pending` (the agent queue) includes the comment's previous
`appliedNote`, `testEvidence`, `verificationNote` when reopened.

## UI integration flow

1. Attach to the active session as today; fetch `GET …/sessions/{id}/hunks`.
2. Render one hunk at a time (or the full list) from `hunks`; show
   `explanation`, `fileSummary`, `layerDescription`, and `risks` with severity
   in text (never color alone).
3. Approve/reject with `PUT …/decision` (optional comment); undo with
   `DELETE …/decision`. Update UI from the returned `progress`.
4. Ask a hunk question with `POST …/hunks/{hunkID}/questions`; poll
   `GET …/hunks` (or the existing 2s session poll) to show the answer.
5. Show `testEvidence` and `verification` on feedback; let the reviewer call
   `POST …/feedback/{feedbackID}/verify` with `verified` or `reopened`.
6. Exit at any time; reopening the same session returns the same decisions,
   questions, evidence and progress.
