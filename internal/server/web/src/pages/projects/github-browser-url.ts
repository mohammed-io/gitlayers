// URL + navigation model for the GitHub PR browser hosted on the Projects
// page. Native GitHub paths (/owner/repo/pulls, /owner/repo/stacks,
// /owner/repo/pull/N plus ?q=&page=...) are normalized into the app's
// #/gh/owner/repo/pulls hash. Kept pure and React-free so
// back/forward, deep links and browser actions share one source of truth.

export type GithubTab = "pulls" | "stacks";
export type PullState = "open" | "closed" | "all";
export type GithubKind = "pulls" | "stacks" | "pull";

export interface GithubView {
  kind: GithubKind;
  /** "owner/repo" */
  repo: string;
  owner: string;
  repoName: string;
  number?: number;
  stackId?: string;
  /** Tab to show; a PR deep link previews on the pulls tab. */
  tab: GithubTab;
  state: PullState;
  q: string;
  page: number;
  sort: string;
  direction: string;
  base: string;
  head: string;
  /** "" or a viewer-relative list such as "authored". */
  scope?: string;
}

export const SCOPES = new Set(["authored", "assigned", "involves", "review-requested"]);
const OWNER_RE = /^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$/;
const REPO_RE = /^[A-Za-z0-9_.-]+$/;
const STATE_VALUES: PullState[] = ["open", "closed", "all"];
const SORT_VALUES = new Set(["created", "updated", "comments", "long-running"]);
const DIRECTION_VALUES = new Set(["asc", "desc"]);
export const PAGE_SIZE = 100;

const TRAILING_PATHS: Record<string, true> = {
  changes: true,
  files: true,
  commits: true,
  checks: true,
};

function firstParam(params: URLSearchParams, key: string): string {
  return (params.get(key) ?? "").trim();
}

function parsePositiveInt(raw: string): number | null {
  if (!/^[1-9]\d*$/.test(raw)) return null;
  const value = Number(raw);
  return Number.isSafeInteger(value) ? value : null;
}

function parseState(raw: string): PullState {
  const lower = raw.toLowerCase();
  return (STATE_VALUES as string[]).includes(lower) ? (lower as PullState) : "open";
}

function decodeSegment(segment: string): string | null {
  try {
    const decoded = decodeURIComponent(segment);
    return decoded && decoded !== "." && decoded !== ".." && !decoded.includes("/")
      ? decoded
      : null;
  } catch {
    return null;
  }
}

function parsePathAndQuery(raw: string): { segments: string[]; params: URLSearchParams } | null {
  let value = raw.trim();
  if (!value) return null;
  // Reject raw dot-segment traversal before WHATWG URL normalization folds it.
  const rawPath = value.split(/[?#]/)[0];
  if (/\/(?:\.|%2e){1,2}(?:\/|$)/i.test(rawPath)) return null;
  // A bare "owner/repo..." has no scheme; a full URL must be github.com.
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(value)) {
    let url: URL;
    try {
      url = new URL(value);
    } catch {
      return null;
    }
    const host = url.hostname.toLowerCase().replace(/^www\./, "");
    if (host !== "github.com") return null;
    return {
      segments: url.pathname.split("/").filter(Boolean),
      params: url.searchParams,
    };
  }
  // Accept "github.com/owner/repo" without a scheme.
  value = value.replace(/^github\.com\//i, "");
  // Reject other hosts pasted without a scheme (gitlab.com/a/b, example.com/...).
  if (/^[a-z0-9-]+(?:\.[a-z0-9-]+)+\//i.test(value)) return null;
  const qIndex = value.indexOf("?");
  const pathPart = qIndex === -1 ? value : value.slice(0, qIndex);
  const search = qIndex === -1 ? "" : value.slice(qIndex + 1);
  return {
    segments: pathPart.split("/").filter(Boolean),
    params: new URLSearchParams(search),
  };
}

/**
 * Parse user input, a native GitHub path, or a full GitHub URL into a
 * browser view. Accepts:
 *   owner/repo
 *   owner/repo/pulls?q=...&page=2
 *   owner/repo/stacks[/<id>]
 *   owner/repo/pull/123[/files]
 *   https://github.com/<same>
 * Returns null for malformed input, other hosts and path traversal.
 */
export function parseGithubView(input: string): GithubView | null {
  const parsed = parsePathAndQuery(input);
  if (!parsed) return null;
  const { segments, params } = parsed;
  if (segments.length < 2) return null;

  const owner = decodeSegment(segments[0]);
  const repoName = decodeSegment(segments[1]);
  if (
    !owner ||
    !repoName ||
    !OWNER_RE.test(owner) ||
    !REPO_RE.test(repoName) ||
    repoName.endsWith(".git")
  ) return null;
  // Reject hidden / traversal-ish repo names early.
  if (repoName === "." || repoName === "..") return null;

  const query = params;
  let kind: GithubKind;
  let number: number | undefined;
  let stackId: string | undefined;

  const section = (segments[2] ?? "").toLowerCase();
  if (segments.length === 2 || section === "pulls") {
    if (segments.length > 3) return null;
    kind = "pulls";
  } else if (section === "stacks") {
    if (segments.length > 4) return null;
    kind = "stacks";
    if (segments[3]) {
      stackId = decodeSegment(segments[3]) ?? undefined;
      if (!stackId) return null;
    }
  } else if (section === "pull") {
    const pr = segments[3] ? parsePositiveInt(segments[3]) : null;
    if (pr == null) return null;
    if (segments.length > 4 && !TRAILING_PATHS[(segments[4] ?? "").toLowerCase()]) {
      return null;
    }
    if (segments.length > 6) return null;
    kind = "pull";
    number = pr;
  } else {
    return null;
  }

  const state = parseState(firstParam(query, "state"));
  const page = parsePositiveInt(firstParam(query, "page")) ?? 1;
  const q = firstParam(query, "q");
  const sortRaw = firstParam(query, "sort");
  const directionRaw = firstParam(query, "direction");
  const base = firstParam(query, "base");
  const head = firstParam(query, "head");

  return {
    kind,
    repo: `${owner}/${repoName}`,
    owner,
    repoName,
    number,
    stackId,
    tab: kind === "stacks" ? "stacks" : "pulls",
    state,
    q,
    page,
    sort: SORT_VALUES.has(sortRaw) ? sortRaw : "",
    direction: DIRECTION_VALUES.has(directionRaw) ? directionRaw : "",
    scope: SCOPES.has(firstParam(query, "scope")) ? firstParam(query, "scope") : "",
    base,
    head,
  };
}

/** Canonical native GitHub URL (with query) for a parsed view. */
export function githubViewUrl(view: GithubView): string {
  const base = `https://github.com/${view.owner}/${view.repoName}`;
  if (view.kind === "pull" && view.number != null) {
    return `${base}/pull/${view.number}`;
  }
  const path = view.kind === "stacks"
    ? `${base}/stacks${view.stackId ? `/${encodeURIComponent(view.stackId)}` : ""}`
    : `${base}/pulls`;
  const params = new URLSearchParams();
  if (view.state !== "open") params.set("state", view.state);
  if (view.q.trim()) params.set("q", view.q.trim());
  if (view.page > 1) params.set("page", String(view.page));
  if (view.sort) params.set("sort", view.sort);
  if (view.direction) params.set("direction", view.direction);
  if (view.base.trim()) params.set("base", view.base.trim());
  if (view.head.trim()) params.set("head", view.head.trim());
  if (view.scope) params.set("scope", view.scope);
  const query = params.toString();
  return query ? `${path}?${query}` : path;
}

/** Keep the GitHub path and filters readable in copied links. */
export function githubHashFor(url: string): string {
  const remote = new URL(url);
  return `#/gh${remote.pathname}${remote.search}`;
}

/** Build an app hash directly from a parsed view. */
export function githubHashForView(view: GithubView): string {
  return githubHashFor(githubViewUrl(view));
}

/** Accept old bookmarks as well as canonical GitHub paths. */
export function githubParamFromHash(hash: string): string | null {
  const withoutHash = hash.startsWith("#") ? hash.slice(1) : hash;
  if (withoutHash.startsWith("/gh/")) return `https://github.com${withoutHash.slice(3)}`;
  const queryIndex = withoutHash.indexOf("?");
  if (queryIndex === -1) return null;
  const path = withoutHash.slice(0, queryIndex);
  if (path !== "/projects" && path !== "projects") return null;
  const value = new URLSearchParams(withoutHash.slice(queryIndex + 1)).get("github");
  return value && value.trim() ? value.trim() : null;
}

/** Parse the repository, view and filters from the address bar. */
export function githubViewFromHash(hash: string): GithubView | null {
  const param = githubParamFromHash(hash);
  return param ? parseGithubView(param) : null;
}

/**
 * URL sent to POST /api/pulls/resolve. Query filters stay client-side and in
 * the hash; the API takes state/page/perPage explicitly.
 */
export function resolveUrlFor(view: GithubView): string {
  const base = `https://github.com/${view.owner}/${view.repoName}`;
  if (view.kind === "pull" && view.number != null) return `${base}/pull/${view.number}`;
  if (view.kind === "stacks") {
    // The API resolves repo stacks only (/stacks); a deep-linked stack id is
    // kept in the hash for selection but not sent as a path segment.
    return `${base}/stacks`;
  }
  return `${base}/pulls`;
}

export function resolveBodyFor(view: GithubView): Record<string, unknown> {
  return view.scope ? { ...baseBodyFor(view), scope: view.scope } : baseBodyFor(view);
}

function baseBodyFor(view: GithubView): Record<string, unknown> {
  if (view.kind === "pull") return { url: resolveUrlFor(view) };
  return {
    url: resolveUrlFor(view),
    state: view.state,
    page: view.page,
    perPage: PAGE_SIZE,
  };
}

/** Human-readable input seed shown in the repo/PR field. */
export function viewInputText(view: GithubView): string {
  if (view.kind === "pull" && view.number != null) return `${view.repo}/pull/${view.number}`;
  if (view.kind === "stacks") {
    return `${view.repo}/stacks${view.stackId ? `/${view.stackId}` : ""}`;
  }
  return `${view.repo}/pulls`;
}

/** Normalize free-form input to a view; defaults a bare repo to its pulls tab. */
export function viewForInput(input: string): GithubView | null {
  const view = parseGithubView(input);
  if (!view) return null;
  return view;
}

/** Switch browser tabs (leaving a PR preview clears the PR target). */
export function viewWithTab(view: GithubView, tab: GithubTab): GithubView {
  if (tab === "stacks") {
    return {
      ...view,
      kind: "stacks",
      tab: "stacks",
      number: undefined,
      stackId: view.kind === "stacks" ? view.stackId : undefined,
      page: view.kind === "stacks" ? view.page : 1,
    };
  }
  return {
    ...view,
    kind: "pulls",
    tab: "pulls",
    number: undefined,
    stackId: undefined,
    page: view.kind === "pulls" ? view.page : 1,
  };
}

/** A repo pulls-list view preserving repo/state/filter/page from any view. */
export function pullsViewFor(view: GithubView): GithubView {
  return { ...view, kind: "pulls", tab: "pulls", number: undefined, stackId: undefined };
}

/** Update one or more list controls while preserving the rest of the view. */
export function withViewChanges(
  view: GithubView,
  changes: Partial<Pick<GithubView, "state" | "q" | "page" | "sort" | "direction" | "base" | "head" | "scope">>,
): GithubView {
  const next: GithubView = { ...view, ...changes };
  // Any filter change resets pagination unless the caller set it explicitly.
  if (changes.page === undefined && (
    changes.q !== undefined ||
    changes.state !== undefined ||
    changes.base !== undefined ||
    changes.head !== undefined ||
    changes.sort !== undefined ||
    changes.direction !== undefined
  )) {
    next.page = 1;
  }
  return next;
}

export function hasActiveFilters(view: GithubView): boolean {
  return (
    view.q.trim() !== "" ||
    view.state !== "open" ||
    view.base.trim() !== "" ||
    view.head.trim() !== "" ||
    view.sort !== ""
  );
}
