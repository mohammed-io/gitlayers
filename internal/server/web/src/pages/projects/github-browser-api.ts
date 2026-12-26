// Client + types for PULLS-API.md (GitHub PR browser). Calls go only to this
// local letsreview server; the server talks to GitHub on explicit resolve/open
// requests and never on polling. Nothing here posts to GitHub.

import type { GithubView } from "./github-browser-url.ts";
import { resolveBodyFor, resolveUrlFor } from "./github-browser-url.ts";

export interface PullUser {
  login: string;
  avatarUrl?: string;
  url?: string;
}

export interface PullRef {
  ref: string;
  sha?: string;
  repo?: string;
  repoUrl?: string;
}

export interface PullLabel {
  name: string;
  color?: string;
}

export interface PullCommit {
  sha: string;
  message: string;
  authorName?: string;
  authorEmail?: string;
  authorLogin?: string;
  authoredAt?: string;
  committedAt?: string;
  url?: string;
  committerName?: string;
}

export interface StackMembership {
  status: "github_stack" | "not_in_stack" | "unsupported" | "unavailable" | string;
  stackId?: number;
  stackNumber?: number;
  position?: number;
  size?: number;
  baseRef?: string;
  baseSha?: string;
  reason?: string;
}

export interface StackSupport {
  status: "supported" | "unsupported" | "unavailable" | string;
  reason?: string;
  httpStatus?: number;
  apiVersion?: string;
}

export interface PullSummary {
  number: number;
  title: string;
  state: string;
  draft: boolean;
  merged: boolean;
  mergedAt?: string;
  url: string;
  author?: string;
  baseRef: string;
  baseSha?: string;
  headRef: string;
  headSha?: string;
  headRepo?: string;
  crossFork: boolean;
  createdAt?: string;
  updatedAt?: string;
  stack?: StackMembership;
  additions?: number;
  deletions?: number;
  comments?: number;
  checks?: { passed: number; failed: number; pending: number; total: number; items: { name: string; state: string; detail: string; url: string }[] };
  tasksDone?: number;
  tasksTotal?: number;
  stackPosition?: number;
  stackSize?: number;
}

export interface PullDetail {
  number: number;
  nodeId?: string;
  title: string;
  description: string;
  state: string;
  draft: boolean;
  merged: boolean;
  mergedAt?: string;
  createdAt?: string;
  updatedAt?: string;
  closedAt?: string;
  url: string;
  author: PullUser;
  base: PullRef;
  head: PullRef;
  crossFork: boolean;
  additions: number;
  deletions: number;
  changedFiles: number;
  commitsCount: number;
  commits: PullCommit[];
  labels: PullLabel[];
  mergeCommitSha?: string;
  stackMembership?: StackMembership;
}

export interface PullStackEntry {
  position: number;
  number: number;
  title?: string;
  state?: string;
  draft?: boolean;
  mergedAt?: string;
  headRef?: string;
  headSha?: string;
  url?: string;
  author?: string;
}

export interface PullStack {
  kind: "github_stack" | string;
  source: "github" | string;
  id?: number;
  number: number;
  url?: string;
  baseRef: string;
  open: boolean;
  createdAt?: string;
  pullRequests: PullStackEntry[];
}

export interface InferredChain {
  kind: "inferred_chain" | string;
  source: "inferred" | string;
  confirmed: boolean;
  reason: string;
  baseRef?: string;
  pullRequests: PullStackEntry[];
}

export interface PullPagination {
  page: number;
  perPage: number;
}

export interface PullTarget {
  kind: string;
  host: string;
  owner: string;
  repo: string;
  number?: number;
  url: string;
}

export interface PullResolveResult {
  counts?: { open: number; closed: number };
  kind: string;
  target: PullTarget;
  provider: string;
  pullRequests: PullSummary[];
  stacks: PullStack[];
  inferredChains: InferredChain[];
  stackSupport: StackSupport;
  pull?: PullDetail;
  stack?: PullStack;
  stackMembership?: StackMembership;
  inferredChain?: InferredChain;
  pagination?: PullPagination;
  notices?: string[];
}

export interface PullLocalInfo {
  isolated: boolean;
  synthetic: boolean;
  reusedCheckout: boolean;
  reusedSession: boolean;
  workspacePath: string;
  branch: string;
  remoteDiffBytes?: number;
  remoteDiffHash?: string;
}

export interface PullOpenResult {
  project: { id: string; repo?: string; repoPath?: string };
  session: { id: string; title?: string };
  pull: PullDetail;
  stack?: PullStack;
  stackMembership: StackMembership;
  provider: string;
  local: PullLocalInfo;
  warnings: string[];
  notices?: string[];
}

export interface PullManifest {
  projectId: string;
  provider: string;
  target: PullTarget;
  pull: PullDetail;
  stack?: PullStack;
  stackMembership?: StackMembership;
  stackSupport?: StackSupport;
  fetchedAt?: string;
  remoteDiffHash?: string;
  warnings?: string[];
}

export interface PullApiErrorPayload {
  error?: string;
  code?: string;
  /** Present on 409 description conflicts: GitHub's current body. */
  body?: string;
}

export class PullApiError extends Error {
  status: number;
  code?: string;
  body?: string;

  constructor(status: number, payload: PullApiErrorPayload = {}) {
    super(payload.error?.trim() || `GitHub request failed (${status})`);
    this.name = "PullApiError";
    this.status = status;
    this.code = payload.code;
    this.body = payload.body;
  }
}

async function readError(res: Response): Promise<PullApiError> {
  let payload: PullApiErrorPayload = {};
  try {
    payload = (await res.json()) as PullApiErrorPayload;
  } catch {
    // Non-JSON error body; status text is enough.
  }
  return new PullApiError(res.status, payload);
}

export async function resolvePulls(
  view: GithubView,
  signal?: AbortSignal,
): Promise<PullResolveResult> {
  const res = await fetch("/api/pulls/resolve", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ ...resolveBodyFor(view), url: resolveUrlFor(view) }),
    signal,
  });
  if (!res.ok) throw await readError(res);
  return (await res.json()) as PullResolveResult;
}

export type PullJobStep = {
  id: string;
  label: string;
  status: "pending" | "running" | "done" | "failed";
  percent?: number;
  detail?: string;
};

type PullJob = { state: "running" | "done" | "failed"; steps: PullJobStep[]; project?: PullOpenResult["project"]; error?: string };

/**
 * Opens a pull request. Small ones answer at once; large ones are checked out
 * locally, and `onProgress` is called until the project is ready.
 */
export async function openPull(
  url: string,
  onProgress?: (steps: PullJobStep[]) => void,
  signal?: AbortSignal,
): Promise<{ project: PullOpenResult["project"] }> {
  const res = await fetch("/api/pulls/open", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ url }),
    signal,
  });
  if (!res.ok) throw await readError(res);
  if (res.status !== 202) return (await res.json()) as PullOpenResult;
  const { jobId } = (await res.json()) as { jobId: string };
  const path = `/api/pulls/jobs/${encodeURIComponent(jobId)}`;
  signal?.addEventListener("abort", () => void fetch(path, { method: "DELETE" }));
  for (;;) {
    const poll = await fetch(path, { signal });
    if (!poll.ok) throw await readError(poll);
    const job = (await poll.json()) as PullJob;
    onProgress?.(job.steps);
    if (job.state === "failed") throw new Error(job.error || "The local checkout failed.");
    if (job.state === "done" && job.project) return { project: job.project };
    await new Promise((resolve) => setTimeout(resolve, 700));
  }
}

/**
 * Writes a PR description to GitHub. The server refuses (409) unless GitHub's
 * current body still equals expectedBody, so a concurrent edit is never
 * overwritten silently.
 */
export async function updatePullDescription(
  input: { url: string; body: string; expectedBody: string },
  signal?: AbortSignal,
): Promise<string> {
  const res = await fetch("/api/pulls/description", {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
    signal,
  });
  if (!res.ok) throw await readError(res);
  const payload = (await res.json()) as { body: string };
  return payload.body;
}

export async function fetchPullManifest(
  projectID: string,
  signal?: AbortSignal,
): Promise<PullManifest | null> {
  const res = await fetch(`/api/pulls/project/${encodeURIComponent(projectID)}`, {
    signal,
  });
  if (res.status === 404) return null;
  if (!res.ok) throw await readError(res);
  return (await res.json()) as PullManifest;
}

/** Friendly, safe error text for the browser and PR preview. */
export function pullErrorMessage(error: unknown): string {
  if (error instanceof PullApiError) {
    switch (error.status) {
      case 401:
        return "GitHub sign-in is required. Run `gh auth login` (or set GH_TOKEN / GITHUB_TOKEN on the server).";
      case 403:
        return "GitHub denied access to this repository. Check your token or CLI permissions.";
      case 404:
        return "Pull request or repository not found, or your GitHub account cannot access it.";
      case 409:
        return "This description changed on GitHub since it was loaded. Cancel to load the latest text, then edit again.";
      case 429:
        return "GitHub rate limit reached. Try again later.";
      case 413:
        return "This pull request is too large to load in the browser.";
      default:
        return error.message;
    }
  }
  if (error instanceof Error && error.message) return error.message;
  return "Could not load pull requests.";
}
