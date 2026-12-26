// Pure filtering, sorting and formatting for the GitHub PR browser and the
// Overview PR panel. Native GitHub `q` filters are evaluated client-side over
// the fetched page so the browser works with the API's documented fields.

import type {
  InferredChain,
  PullCommit,
  PullDetail,
  PullStack,
  PullStackEntry,
  PullSummary,
  StackMembership,
} from "./github-browser-api";

export type PullDisplayState = "open" | "draft" | "merged" | "closed";

export interface PullStateLabel {
  label: string;
  kind: PullDisplayState;
}

export function pullState(pr: {
  state?: string;
  draft?: boolean;
  merged?: boolean;
}): PullStateLabel {
  const state = (pr.state ?? "").toLowerCase();
  if (pr.merged) return { label: "Merged", kind: "merged" };
  if (state === "open" && pr.draft) return { label: "Draft", kind: "draft" };
  if (state === "open") return { label: "Open", kind: "open" };
  if (state === "closed") return { label: "Closed", kind: "closed" };
  return { label: state ? state[0].toUpperCase() + state.slice(1) : "Unknown", kind: "closed" };
}

export function pullStateMatches(
  pr: { state?: string; draft?: boolean; merged?: boolean },
  state: "open" | "closed" | "all",
): boolean {
  if (state === "all") return true;
  const s = (pr.state ?? "").toLowerCase();
  const open = s === "open" && !pr.merged;
  return state === "open" ? open : !open;
}

export interface QueryTerm {
  key: string;
  value: string;
  negated: boolean;
}

export interface ParsedPullQuery {
  free: string[];
  terms: QueryTerm[];
}

const QUALIFIER_KEYS = new Set(["is", "author", "base", "head"]);

export function parsePullQuery(q: string): ParsedPullQuery {
  const free: string[] = [];
  const terms: QueryTerm[] = [];
  const re = /"([^"]*)"|(\S+)/g;
  let match: RegExpExecArray | null;
  while ((match = re.exec(q)) !== null) {
    const raw = (match[1] ?? match[2] ?? "").trim();
    if (!raw) continue;
    let negated = false;
    let token = raw;
    while (token.startsWith("-") && token.length > 1) {
      negated = !negated;
      token = token.slice(1);
    }
    const colon = token.indexOf(":");
    if (colon > 0) {
      const key = token.slice(0, colon).toLowerCase();
      const value = token.slice(colon + 1).toLowerCase();
      if (QUALIFIER_KEYS.has(key) && value) {
        // `is:pr` is the default population of every list here.
        if (key === "is" && value === "pr") continue;
        terms.push({ key, value, negated });
        continue;
      }
    }
    free.push(negated ? `-${token}` : token);
  }
  return { free, terms };
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function textMatches(haystack: string, token: string): boolean {
  const term = token.toLowerCase();
  if (!term) return true;
  // Numeric/#number tokens match whole PR numbers, not "1" inside "123".
  const number = term.startsWith("#") ? term.slice(1) : term;
  if (/^\d+$/.test(number)) {
    return new RegExp(`(^|\\D)${escapeRegExp(number)}(\\D|$)`).test(haystack);
  }
  return haystack.toLowerCase().includes(term);
}

interface MatchFields {
  number: number;
  title: string;
  state?: string;
  draft?: boolean;
  merged?: boolean;
  author?: string;
  baseRef?: string;
  headRef?: string;
}

function matchesTerm(fields: MatchFields, term: QueryTerm): boolean {
  const { key, value } = term;
  let hit = false;
  switch (key) {
    case "is": {
      const state = pullState(fields);
      switch (value) {
        case "open":
          hit = state.kind === "open" || state.kind === "draft";
          break;
        case "closed":
          hit = state.kind === "closed" || state.kind === "merged";
          break;
        case "merged":
          hit = state.kind === "merged";
          break;
        case "draft":
          hit = !!fields.draft;
          break;
        case "pr":
          hit = true;
          break;
        default:
          hit = false;
      }
      break;
    }
    case "author": {
      const wanted = value.replace(/^@/, "");
      const actual = (fields.author ?? "").replace(/^@/, "").toLowerCase();
      hit = actual === wanted;
      break;
    }
    case "base":
      hit = (fields.baseRef ?? "").toLowerCase() === value;
      break;
    case "head":
      hit = (fields.headRef ?? "").toLowerCase() === value;
      break;
    default:
      hit = false;
  }
  return term.negated ? !hit : hit;
}

function matchesPullQuery(fields: MatchFields, query: ParsedPullQuery): boolean {
  if (!query.terms.every((term) => matchesTerm(fields, term))) return false;
  if (query.free.length === 0) return true;
  const haystack = [
    fields.title,
    `#${fields.number}`,
    String(fields.number),
    fields.author ?? "",
    fields.baseRef ?? "",
    fields.headRef ?? "",
    pullState(fields).label,
  ].join(" ");
  return query.free.every((token) => {
    const negated = token.startsWith("-");
    const value = negated ? token.slice(1) : token;
    const hit = textMatches(haystack, value);
    return negated ? !hit : hit;
  });
}

export function matchesPull(pr: PullSummary, q: string): boolean {
  const query = parsePullQuery(q);
  return matchesPullQuery(
    {
      number: pr.number,
      title: pr.title,
      state: pr.state,
      draft: pr.draft,
      merged: pr.merged,
      author: pr.author,
      baseRef: pr.baseRef,
      headRef: pr.headRef,
    },
    query,
  );
}

export function matchesStackEntry(
  entry: PullStackEntry,
  q: string,
  stackBase?: string,
): boolean {
  const query = parsePullQuery(q);
  return matchesPullQuery(
    {
      number: entry.number,
      title: entry.title ?? "",
      state: entry.state,
      draft: entry.draft,
      merged: entry.state?.toLowerCase() === "closed" && !!entry.mergedAt,
      author: entry.author,
      baseRef: stackBase,
      headRef: entry.headRef,
    },
    query,
  );
}

export function matchesPullDetail(detail: PullDetail, q: string): boolean {
  const query = parsePullQuery(q);
  return matchesPullQuery(
    {
      number: detail.number,
      title: detail.title,
      state: detail.state,
      draft: detail.draft,
      merged: detail.merged,
      author: detail.author?.login,
      baseRef: detail.base?.ref,
      headRef: detail.head?.ref,
    },
    query,
  );
}

export interface PullFilter {
  q: string;
  state: "open" | "closed" | "all";
  base?: string;
  head?: string;
  sort?: string;
  direction?: string;
}

function timeValue(iso?: string): number {
  if (!iso) return 0;
  const value = new Date(iso).getTime();
  return Number.isFinite(value) ? value : 0;
}

export function sortPulls(
  pulls: PullSummary[],
  sort?: string,
  direction?: string,
): PullSummary[] {
  if (!sort) return pulls;
  if (sort !== "updated" && sort !== "created") return pulls;
  const sign = direction === "asc" ? 1 : -1;
  const key = (pr: PullSummary) =>
    timeValue(sort === "created" ? pr.createdAt : pr.updatedAt);
  return [...pulls].sort((a, b) => {
    const delta = key(a) - key(b);
    return delta !== 0 ? delta * sign : a.number - b.number;
  });
}

export interface FilteredPulls {
  pulls: PullSummary[];
  total: number;
}

/** Apply state, base/head qualifiers, q and sort to the fetched PR page. */
export function filterPullRequests(
  pulls: PullSummary[],
  filter: PullFilter,
): FilteredPulls {
  const stateMatched = pulls.filter((pr) => pullStateMatches(pr, filter.state));
  const base = filter.base?.trim().toLowerCase();
  const head = filter.head?.trim().toLowerCase();
  const narrowed = stateMatched.filter((pr) => {
    if (base && (pr.baseRef ?? "").toLowerCase() !== base) return false;
    if (head && (pr.headRef ?? "").toLowerCase() !== head) return false;
    return matchesPull(pr, filter.q);
  });
  return {
    pulls: sortPulls(narrowed, filter.sort, filter.direction),
    total: pulls.length,
  };
}

export function filterStacks(stacks: PullStack[], q: string): PullStack[] {
  const query = parsePullQuery(q);
  if (query.free.length === 0 && query.terms.length === 0) return stacks;
  const out: PullStack[] = [];
  for (const stack of stacks) {
    const stackFields = `stack #${stack.number} ${stack.baseRef ?? ""}`;
    const stackMatches = query.free.length > 0 && query.free.every((token) => {
      const negated = token.startsWith("-");
      const value = negated ? token.slice(1) : token;
      const hit = textMatches(stackFields, value);
      return negated ? !hit : hit;
    });
    if (stackMatches && query.terms.length === 0) {
      out.push(stack);
      continue;
    }
    const entries = stack.pullRequests.filter((entry) =>
      matchesStackEntry(entry, q, stack.baseRef),
    );
    if (entries.length > 0) out.push({ ...stack, pullRequests: entries });
  }
  return out;
}

export function filterInferredChains(
  chains: InferredChain[],
  q: string,
): InferredChain[] {
  const query = parsePullQuery(q);
  if (query.free.length === 0 && query.terms.length === 0) return chains;
  const out: InferredChain[] = [];
  for (const chain of chains) {
    const entries = chain.pullRequests.filter((entry) =>
      matchesStackEntry(entry, q, chain.baseRef),
    );
    if (entries.length > 0) out.push({ ...chain, pullRequests: entries });
  }
  return out;
}

/** PR numbers that belong to an inferred chain (not an actual GitHub stack). */
export function inferredChainNumbers(chains: InferredChain[]): Set<number> {
  const numbers = new Set<number>();
  for (const chain of chains) {
    for (const entry of chain.pullRequests) numbers.add(entry.number);
  }
  return numbers;
}

export interface ChainEntryMatch {
  chain: InferredChain;
  index: number;
  length: number;
}

/** Find a PR's inferred chain position for detail badges. */
export function findInferredChain(
  chains: InferredChain[],
  prNumber: number,
): ChainEntryMatch | null {
  for (const chain of chains) {
    const index = chain.pullRequests.findIndex((entry) => entry.number === prNumber);
    if (index >= 0) {
      return { chain, index, length: chain.pullRequests.length };
    }
  }
  return null;
}

export function stackPositionLabel(
  stack: PullStack,
  prNumber: number,
): string {
  const index = stack.pullRequests.findIndex((entry) => entry.number === prNumber);
  if (index === -1) return `Stack #${stack.number}`;
  return `Stack #${stack.number} · ${index + 1} of ${stack.pullRequests.length}`;
}

export function membershipLabel(m?: StackMembership | null): string {
  if (!m) return "";
  switch (m.status) {
    case "github_stack":
      if (m.position && m.size) return `GitHub stack · ${m.position} of ${m.size}`;
      return "In a GitHub stack";
    case "not_in_stack":
      return "Not in a GitHub stack";
    case "unsupported":
      return "Stack metadata unsupported";
    case "unavailable":
      return "Stack metadata unavailable";
    default:
      return m.status;
  }
}

export function membershipIsStack(m?: StackMembership | null): boolean {
  return m?.status === "github_stack";
}

/** Relative time in compact GitHub-like form; empty for missing dates. */
export function relativeTime(iso?: string, now = Date.now()): string {
  if (!iso) return "";
  const time = new Date(iso).getTime();
  if (!Number.isFinite(time)) return "";
  const seconds = Math.max(0, Math.round((now - time) / 1000));
  if (seconds < 60) return "just now";
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  if (days < 35) return `${days}d ago`;
  const months = Math.floor(days / 30);
  if (months < 12) return `${months}mo ago`;
  return `${Math.floor(days / 365)}y ago`;
}

export function formatDateTime(iso?: string): string {
  if (!iso) return "";
  const date = new Date(iso);
  if (!Number.isFinite(date.getTime())) return "";
  return date.toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function shortSha(sha?: string): string {
  return sha ? sha.slice(0, 7) : "";
}

export function commitHeadline(message?: string): string {
  if (!message) return "";
  const newline = message.indexOf("\n");
  return (newline === -1 ? message : message.slice(0, newline)).trim();
}

export function commitBody(message?: string): string {
  if (!message) return "";
  const newline = message.indexOf("\n");
  return newline === -1 ? "" : message.slice(newline + 1).trim();
}

export interface CommitDisplay {
  sha: string;
  headline: string;
  body: string;
  author: string;
  date?: string;
  url?: string;
}

export function commitDisplays(commits: PullCommit[]): CommitDisplay[] {
  return commits.map((commit) => ({
    sha: commit.sha,
    headline: commitHeadline(commit.message),
    body: commitBody(commit.message),
    author:
      commit.authorName ||
      commit.authorLogin ||
      commit.committerName ||
      "Unknown author",
    date: commit.authoredAt || commit.committedAt,
    url: commit.url,
  }));
}

export function initials(name?: string): string {
  const cleaned = (name ?? "").trim();
  if (!cleaned) return "?";
  const parts = cleaned.split(/[\s._-]+/).filter(Boolean);
  if (parts.length === 0) return "?";
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return `${parts[0][0]}${parts[parts.length - 1][0]}`.toUpperCase();
}

export function countLabel(n: number, singular: string, plural = `${singular}s`): string {
  return `${n} ${n === 1 ? singular : plural}`;
}

export function stateCounts(pulls: PullSummary[]): { open: number; total: number } {
  const open = pulls.filter((pr) => pullStateMatches(pr, "open")).length;
  return { open, total: pulls.length };
}
