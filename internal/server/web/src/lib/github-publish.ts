import type { Feedback } from "../types";

// GitHub PR inline comment delivery (GITHUB-API.md). Pure request/response
// helpers and the mocked-friendly POST call; nothing here posts on load — the
// UI calls requestPublishGitHubComments only after an explicit confirmation.

export type PublishTransport = "gh" | "api";
export const DEFAULT_PUBLISH_TRANSPORT: PublishTransport = "gh";

/** Exact visible attribution line the server appends to every posted body. */
export const PUBLISH_ATTRIBUTION = "comment by letsreview";

export interface GitHubPublishRequest {
  /** PR number ("123") or GitHub pull request URL. */
  pr: string;
  /** Explicit subset; omit/empty means every unresolved human comment. */
  commentIds?: string[];
  transport?: PublishTransport;
  sides?: Record<string, "LEFT" | "RIGHT">;
}

export interface GitHubPublishPR {
  number: number;
  url?: string;
  owner?: string;
  repo?: string;
  fullName?: string;
  headSha?: string;
  state?: string;
}

export type GitHubPublishResultStatus =
  | "posted"
  | "already_posted"
  | "skipped"
  | "failed"
  | "in_progress";

export interface GitHubPublishResultItem {
  commentId: string;
  status: GitHubPublishResultStatus | string;
  filePath?: string;
  side?: "LEFT" | "RIGHT" | string;
  line?: number;
  startLine?: number;
  startSide?: string;
  githubCommentId?: string;
  url?: string;
  error?: string;
  reason?: string;
}

export interface GitHubPublishCounts {
  posted: number;
  alreadyPosted: number;
  skipped: number;
  failed: number;
  inProgress: number;
}

export type GitHubPublishStatus =
  | "posted"
  | "up_to_date"
  | "partial"
  | "failed"
  | "nothing_to_post";

export interface GitHubPublishResponse {
  status: GitHubPublishStatus | string;
  transport?: PublishTransport | string;
  pr?: GitHubPublishPR;
  commitId?: string;
  results: GitHubPublishResultItem[];
  counts: GitHubPublishCounts;
}

export interface GitHubCoordinateError {
  commentId: string;
  filePath?: string;
  startLine?: number;
  endLine?: number;
  reason: string;
}

export interface GitHubPublishErrorPayload {
  error?: string;
  code?: string;
  reason?: string;
  details?: Record<string, unknown>;
  commentId?: string;
  errors?: GitHubCoordinateError[];
}

export class GitHubPublishApiError extends Error {
  status: number;
  code?: string;
  reason?: string;
  details?: Record<string, unknown>;
  commentId?: string;
  coordinateErrors: GitHubCoordinateError[];

  constructor(status: number, payload: GitHubPublishErrorPayload = {}) {
    super(payload.error?.trim() || `GitHub publish failed (${status})`);
    this.name = "GitHubPublishApiError";
    this.status = status;
    this.code = payload.code;
    this.reason = payload.reason;
    this.details = payload.details;
    this.commentId = payload.commentId;
    this.coordinateErrors = Array.isArray(payload.errors)
      ? payload.errors
      : [];
  }
}

export function publishEndpoint(projectID: string, sessionID: string): string {
  return `/api/projects/${encodeURIComponent(projectID)}/sessions/${encodeURIComponent(sessionID)}/github/pr-comments`;
}

export function transportLabel(transport: PublishTransport): string {
  return transport === "api" ? "GitHub API" : "gh CLI";
}

export function isPublishTransport(value: unknown): value is PublishTransport {
  return value === "gh" || value === "api";
}

/** Client-side PR target check before opening the confirmation step. */
export function prTargetError(value: string): string | null {
  const v = value.trim();
  if (!v) return "Enter a pull request number or GitHub pull request URL.";
  if (/^\d+$/.test(v)) {
    return Number(v) > 0
      ? null
      : "PR number must be a positive number or a GitHub pull request URL.";
  }
  let url: URL;
  try {
    url = new URL(v);
  } catch {
    return "Use a PR number or https://github.com/owner/repo/pull/123.";
  }
  if (url.protocol !== "https:" && url.protocol !== "http:") {
    return "Use a PR number or https://github.com/owner/repo/pull/123.";
  }
  if (url.hostname.toLowerCase() !== "github.com") {
    return "Use a GitHub pull request URL (github.com/owner/repo/pull/123).";
  }
  const match = url.pathname.match(/^\/[^/]+\/[^/]+\/pull\/(\d+)(?:\/|$)/);
  if (!match || Number(match[1]) <= 0) {
    return "That URL is not a GitHub pull request.";
  }
  return null;
}

/**
 * Resolve the commentIds field from the unresolved feedback order and the
 * reviewer's selection. All selected -> omitted (server defaults to all
 * unresolved); a subset -> explicit ids in session order; none -> blocked.
 */
export function selectPublishCommentIds(
  unresolvedIds: string[],
  selectedIds?: ReadonlySet<string> | readonly string[] | null,
): { ok: boolean; commentIds?: string[] } {
  if (unresolvedIds.length === 0) return { ok: false };
  if (!selectedIds) return { ok: true };
  const chosenSet =
    selectedIds instanceof Set
      ? selectedIds
      : new Set(selectedIds as readonly string[]);
  const chosen = unresolvedIds.filter((id) => chosenSet.has(id));
  if (chosen.length === 0) return { ok: false };
  if (chosen.length === unresolvedIds.length) return { ok: true };
  return { ok: true, commentIds: chosen };
}

export function publishFormError(pr: string, selectedCount: number): string | null {
  const prError = prTargetError(pr);
  if (prError) return prError;
  if (selectedCount <= 0) {
    return "Select at least one unresolved comment to publish.";
  }
  return null;
}

export function buildPublishRequest(input: {
  pr: string;
  transport: PublishTransport;
  commentIds?: string[];
}): GitHubPublishRequest {
  const request: GitHubPublishRequest = {
    pr: input.pr.trim(),
    transport: input.transport,
  };
  if (input.commentIds && input.commentIds.length > 0) {
    request.commentIds = [...input.commentIds];
  }
  return request;
}

function parseErrorPayload(text: string): GitHubPublishErrorPayload {
  if (!text) return {};
  try {
    const parsed = JSON.parse(text) as unknown;
    if (parsed && typeof parsed === "object") {
      return parsed as GitHubPublishErrorPayload;
    }
  } catch {
    // Non-JSON error body: show a short safe fallback.
  }
  return { error: text.slice(0, 300) };
}

function numberOr(value: unknown, fallback: number): number {
  return typeof value === "number" && Number.isFinite(value) ? value : fallback;
}

export function publishCountsOf(
  results: GitHubPublishResultItem[],
  counts?: Partial<GitHubPublishCounts> | null,
): GitHubPublishCounts {
  const computed: GitHubPublishCounts = {
    posted: 0,
    alreadyPosted: 0,
    skipped: 0,
    failed: 0,
    inProgress: 0,
  };
  for (const result of results) {
    switch (result.status) {
      case "posted":
        computed.posted++;
        break;
      case "already_posted":
        computed.alreadyPosted++;
        break;
      case "skipped":
        computed.skipped++;
        break;
      case "failed":
        computed.failed++;
        break;
      case "in_progress":
        computed.inProgress++;
        break;
    }
  }
  if (!counts) return computed;
  return {
    posted: numberOr(counts.posted, computed.posted),
    alreadyPosted: numberOr(counts.alreadyPosted, computed.alreadyPosted),
    skipped: numberOr(counts.skipped, computed.skipped),
    failed: numberOr(counts.failed, computed.failed),
    inProgress: numberOr(counts.inProgress, computed.inProgress),
  };
}

export function normalizePublishResponse(value: unknown): GitHubPublishResponse {
  const record = (value && typeof value === "object" ? value : {}) as Partial<GitHubPublishResponse>;
  const results = Array.isArray(record.results)
    ? record.results.map((item) => ({
        ...item,
        commentId: String(item?.commentId ?? ""),
        status: String(item?.status ?? ""),
      }))
    : [];
  return {
    status: typeof record.status === "string" ? record.status : "failed",
    transport: record.transport,
    pr: record.pr,
    commitId: record.commitId,
    results,
    counts: publishCountsOf(results, record.counts),
  };
}

/** POST selected comments to the human-triggered GitHub delivery endpoint. */
export async function requestPublishGitHubComments(
  projectID: string,
  sessionID: string,
  request: GitHubPublishRequest,
  fetchImpl: typeof fetch = fetch,
): Promise<GitHubPublishResponse> {
  const res = await fetchImpl(publishEndpoint(projectID, sessionID), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(request),
  });
  const text = await res.text();
  if (!res.ok) {
    throw new GitHubPublishApiError(res.status, parseErrorPayload(text));
  }
  let parsed: unknown = {};
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      throw new GitHubPublishApiError(res.status, {
        error: "The server returned an unreadable publish response.",
      });
    }
  }
  return normalizePublishResponse(parsed);
}

export function publishStatusLabel(status: string): string {
  switch (status) {
    case "posted":
      return "Published to GitHub";
    case "up_to_date":
      return "Already up to date";
    case "partial":
      return "Partially published";
    case "failed":
      return "Publish failed";
    case "nothing_to_post":
      return "Nothing to publish";
    default:
      return status || "Publish complete";
  }
}

export function resultStatusLabel(status: string): string {
  switch (status) {
    case "posted":
      return "Posted";
    case "already_posted":
      return "Already posted";
    case "skipped":
      return "Skipped";
    case "failed":
      return "Failed";
    case "in_progress":
      return "In progress";
    default:
      return status || "Unknown";
  }
}

export function skipReasonLabel(reason?: string): string {
  if (reason === "resolved") return "Resolved comment skipped.";
  return reason ? `Skipped: ${reason}` : "Skipped.";
}

export function coordinateReasonLabel(reason?: string): string {
  switch (reason) {
    case "invalid_range":
      return "Line range is invalid.";
    case "file_not_in_pr":
      return "File is not part of this pull request.";
    case "file_patch_unavailable":
      return "File has no text diff to anchor a comment.";
    case "line_not_in_diff":
      return "Line is not part of the pull request diff.";
    case "range_spans_hunks":
      return "Range spans more than one hunk.";
    default:
      return reason || "Comment cannot be anchored.";
  }
}

export function coordinateErrorLine(error: GitHubCoordinateError): string {
  const lines =
    error.startLine && error.endLine && error.endLine !== error.startLine
      ? `:${error.startLine}–${error.endLine}`
      : error.startLine
        ? `:${error.startLine}`
        : "";
  const where = error.filePath
    ? `${error.filePath}${lines}`
    : error.commentId;
  return `${where}: ${coordinateReasonLabel(error.reason)}`;
}

export function prVerificationReasonLabel(reason?: string): string {
  switch (reason) {
    case "local_repo_unavailable":
      return "The repository's origin remote could not be read.";
    case "repo_mismatch":
      return "The pull request targets a different repository than this checkout.";
    case "pr_not_open":
      return "The pull request is not open.";
    case "commit_mismatch":
      return "Local HEAD does not match the pull request head commit.";
    case "head_commit_unavailable":
      return "The local HEAD commit could not be read.";
    default:
      return "";
  }
}

export function publishErrorHint(error: GitHubPublishApiError): string {
  if (error.status === 503) {
    if (error.reason === "token_missing") {
      return "Set GITHUB_TOKEN or GH_TOKEN for the letsreview server, or choose gh CLI.";
    }
    if (error.reason === "gh_not_found") {
      return "Install the GitHub CLI (gh) or choose GitHub API.";
    }
  }
  if (error.status === 409 && error.reason) {
    return prVerificationReasonLabel(error.reason);
  }
  return "";
}

export function prLabel(pr?: GitHubPublishPR | null): string {
  if (!pr) return "the pull request";
  if (pr.fullName) return `${pr.fullName}#${pr.number}`;
  if (pr.owner && pr.repo) return `${pr.owner}/${pr.repo}#${pr.number}`;
  return `PR #${pr.number}`;
}

const plural = (count: number, word: string) =>
  `${count} ${word}${count === 1 ? "" : "s"}`;

export function publishResultSummary(response: GitHubPublishResponse): string {
  const counts = publishCountsOf(response.results, response.counts);
  const where = response.pr ? ` to ${prLabel(response.pr)}` : "";
  switch (response.status) {
    case "posted":
      return `Published ${plural(counts.posted, "comment")}${where}.`;
    case "up_to_date": {
      const extras = [
        counts.skipped ? plural(counts.skipped, "comment") + " skipped" : "",
      ].filter(Boolean);
      return `Already posted — no new comments${extras.length ? ` (${extras.join(", ")})` : ""}.`;
    }
    case "partial": {
      const issues = [
        counts.failed ? `${counts.failed} failed` : "",
        counts.inProgress ? `${counts.inProgress} in progress` : "",
      ].filter(Boolean);
      return `Published ${plural(counts.posted, "comment")}${where}${issues.length ? `; ${issues.join(", ")}` : ""}.`;
    }
    case "failed": {
      const issues = [
        counts.failed ? `${counts.failed} failed` : "",
        counts.inProgress ? `${counts.inProgress} in progress` : "",
      ].filter(Boolean);
      return `Nothing was published${issues.length ? ` — ${issues.join(", ")}` : ""}.`;
    }
    case "nothing_to_post":
      return "No unresolved comments were selected to publish.";
    default:
      return response.status;
  }
}

export function retryableCount(response: GitHubPublishResponse): number {
  const counts = publishCountsOf(response.results, response.counts);
  return counts.failed + counts.inProgress;
}

export function canRetryPublish(response: GitHubPublishResponse): boolean {
  return (
    (response.status === "partial" || response.status === "failed") &&
    retryableCount(response) > 0
  );
}

/** Default PR input from live stack metadata, ignoring the local placeholder. */
export function suggestedPR(pr?: {
  owner?: string;
  repo?: string;
  number?: number;
} | null): string {
  if (!pr) return "";
  const owner = (pr.owner ?? "").trim();
  const repo = (pr.repo ?? "").trim();
  const number = pr.number ?? 0;
  if (!owner || !repo || owner.toLowerCase() === "local" || number <= 0) {
    return "";
  }
  return `https://github.com/${owner}/${repo}/pull/${number}`;
}

/** The comment subset eligible for GitHub publishing (unresolved feedback). */
export function unresolvedFeedbackIds(feedback: readonly Feedback[]): string[] {
  return feedback.filter((item) => !item.resolved).map((item) => item.id);
}
