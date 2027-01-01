import { splitSettings } from "./lib/settings-route.ts";
// ---------- domain types ----------
// These mirror the Go view model in internal/changestack exactly; the server
// builds the stack from the live working-tree diff (optionally merged with the
// review pipeline's layers-output.json / findings-output.json).

export type Severity = "critical" | "major" | "minor" | "trivial";

export type FileStatus = "added" | "modified" | "renamed" | "deleted" | "no-diff";

export type DiffRow =
  | {
      type: "ctx";
      oldNo: number;
      newNo: number;
      oldCode: string;
      newCode: string;
    }
  | {
      type: "add";
      newNo: number;
      newCode: string;
    }
  | {
      type: "del";
      oldNo: number;
      oldCode: string;
      delNewNo?: number;
      delNewCode?: string;
    };

export type DiffSection =
  | { type: "collapsed"; count: number }
  | { type: "rows"; rows: DiffRow[] };

/** One per-hunk change summary from the layering pass. */
export interface HunkSummary {
  /** New-file line range this summary describes (start === end: one line). */
  start: number;
  end: number;
  /** Attention-worthiness for a human reviewer. */
  severity: "high" | "medium" | "low" | string;
  text: string;
}

export interface LayerFile {
  path: string;
  lang: string;
  status: FileStatus;
  added: number;
  deleted: number;
  /** Changed lines covered by the test_file marker (subset of added/deleted). */
  testAdded?: number;
  testDeleted?: number;
  binary?: boolean;
  whitespaceOnly?: boolean;
  summary?: string;
  /** Changed hunks of this file in new-file line numbers (server-derived). */
  hunks?: Array<{ newStart: number; newEnd: number }>;
  /** Heuristic-only gitignore match inside the "Should be git ignored" layer. */
  maybeIgnored?: boolean;
  /** Raw unified diff for this file — the frontend parses and renders it. */
  diff: string;
  /**
   * Per-hunk change summaries from the layering pass (attention severity +
   * new-file line range each). Absent until the layers artifact lands.
   */
  hunkSummaries?: HunkSummary[];
}

export interface DiagramParticipant {
  name: string;
}

export interface DiagramMessage {
  from: number; // participant index
  to: number;
  label: string;
  self?: boolean;
}

export interface Diagram {
  title: string;
  note?: string; // what behaves differently now
  participants: DiagramParticipant[];
  messages: DiagramMessage[];
}

export interface Layer {
  id: number;
  title: string;
  shortTitle: string;
  description: string;
  check?: string; // the one thing in this layer a reviewer should try to break
  findings: number; // total finding count
  critical?: number;
  major?: number;
  minor?: number;
  trivial?: number;
  additions: number; // lines added across the layer's files
  deletions: number; // lines removed across the layer's files
  testAdditions?: number; // added lines covered by the test_file marker
  testDeletions?: number; // removed lines covered by the test_file marker
  files: LayerFile[];
  diagrams: Diagram[];
  screens?: Screens;
}

export interface ScreenItem {
  kind: "button" | "round" | "input" | "text" | "heading" | "block" | "progress";
  label: string;
  placeholder?: boolean;
  new?: boolean;
  file?: string;
  line?: number;
  unverified?: boolean;
}

/** The UX flow a layer changes, drawn by the diagrams step. */
export interface Screens {
  screens: { title: string; note?: string; rows: ScreenItem[][] | null }[];
  arrows: { from: number; to: number; on?: string; label: string }[] | null;
}

export interface SecurityConcern {
  id: string; // F1, F2 ...
  title: string;
  detail: string;
  severity: "High" | "Critical";
  status: "Observed";
  files: string[];
  line?: number; // line in files[0]; absent in older reviews
  layerId: number;
  extra?: string;
  evidence: string[];
  question?: string; // set only when a person has to decide
}

export interface BlastStat {
  label: string;
  count: number;
}

export interface BlastNode {
  id: string;
  kind: "layer" | "file";
  title: string;
  sub?: string;
  x: number;
  y: number;
  w?: number;
  lines?: number;
  tags?: string[];
  dependents?: number;
  security?: string[];
  impact?: "changed" | "upstream" | "downstream" | "impacted";
  stack?: number;
  filePath?: string;
  layerId?: number;
  why?: string;
}

export interface BlastEdge {
  from: string;
  to: string;
  kind: "changed" | "upstream" | "downstream" | "impacted";
  label?: string;
  badge?: string;
  confidence?: string;
  detail?: string;
}

// ---------- overview payload (GET /api/.../change-stack/overview) ----------

export interface PR {
  title: string;
  stackTitle: string;
  repo: string;
  number: number;
  owner: string;
  branch: string;
  totalFiles: number;
  openedBy: string;
  updated: string;
  state: string;
}

export interface OverviewStats {
  layers: { count: number; note: string; active: number };
  files: { count: number; added: string; removed: string };
  severity: {
    count: number;
    critical: number;
    major: number;
    minor: number;
    trivial: number;
  };
}

export interface Summary {
  whatChanged: string;
  whyItMatters: string;
  chips: Array<{ label: string; tone: "red" | "neutral" | "orange" }>;
}

export interface ReviewFinding {
  id: string;
  severity: string;
  file: string;
  line: number;
  title: string;
  detail: string;
  status: string;
  labels: string[];
  layerId: number;
  question?: string;
}

export interface PreMergeChecks {
  severity: string;
  heading: string;
  sub: string;
  failed: Array<string | { name: string; status: string }>;
  passing: number;
}

export interface SecurityReview {
  risk: string;
  assessment: string;
  scope: string;
}

export interface Activity {
  counts: { comments: number; coderabbit: number; commits: number; housekeeping: number };
  items: Array<{ kind: string; title: string; when: string }>;
}

/** The whole stack view model served by the Go server (internal/changestack). */
export interface Stack {
  pr: PR;
  overviewStats: OverviewStats;
  summary: Summary;
  findings: ReviewFinding[];
  preMergeChecks: PreMergeChecks;
  securityReview: SecurityReview;
  activity: Activity;
  layers: Layer[];
  securityConcerns: SecurityConcern[];
  blastStats: BlastStat[];
  blastNodes: BlastNode[];
  blastEdges: BlastEdge[];
}

// ---------- review pipeline (POST /api/.../change-stack/pipeline) ----------

export type PipelinePassStatus = "idle" | "pending" | "running" | "done" | "failed";

export interface PipelinePass {
  name: "layers" | "describe" | "security" | "review" | "diagrams" | "deps";
  /** Saved model batches of this pass, when it works in batches. */
  batchesDone?: number;
  batchesTotal?: number;
  title: string;
  status: Exclude<PipelinePassStatus, "idle">;
  harness: string;
  model: string;
  attempt: number;
  startedAt?: string;
  finishedAt?: string;
  durationMs: number;
  error?: string;
}

export interface PipelineSnapshot {
  overall: PipelinePassStatus;
  passes: PipelinePass[];
  updatedAt: string;
  /** Hash of the diff this run was generated from (provenance). */
  diffHash?: string;
  /** True when the live diff no longer matches diffHash — artifacts are from a previous run. */
  stale?: boolean;
}

// ---------- review feedback (server sessions + comments) ----------

export interface Feedback {
  id: string;
  sessionId: string;
  filePath: string;
  startLine: number;
  endLine: number;
  body: string;
  createdAt: string;
  resolved: boolean;
  resolvedAt?: string;
  /** Set once the comment was sent to the review agent ("Send to agent" gate). */
  sentAt?: string;
}

export interface ReviewSession {
  id: string;
  title: string;
  createdAt: string;
}

// ---------- app routes (hash based, per project) ----------
// Hashes carry the project ID so a review session is a shareable URL:
//   #/projects
//   #/<id>/overview
//   #/<id>/blast-radius
//   #/<id>/layers/<n>[?view=files|diagrams][&fileIndex=<i> | &file=<path>]
// <id> is a path such as gh/owner/repo, gh/owner/repo/pulls/332 or
// local/folder. Older hashed IDs live under #/project/<id>/.
// Project-less forms (#/overview, #/layers/1) only exist in static demo
// preview; with a server the app redirects them to #/projects.

export type Route =
  | { name: "projects"; projectID?: string }
  | { name: "overview"; projectID?: string }
  | { name: "blast"; projectID?: string }
  | { name: "pipeline"; pass?: string; projectID?: string }
  | { name: "layer"; layerId: number; view?: "files" | "diagrams"; fileIndex?: number; line?: number; projectID?: string }
  | { name: "files"; file?: string; /** Diff line to scroll to on arrival. */ line?: number; projectID?: string }
  | { name: "comments"; projectID?: string }
  | { name: "history"; projectID?: string };

/**
 * A route that always renders a project-scoped hash — what navigation uses.
 * Server-side pages pass their route's projectID explicitly: there is NO
 * fallback lookup, so a missing ID can only produce a project-less hash,
 * which on a server redirects to the projects list. Demo preview (no server)
 * navigates with project-less hashes by design.
 */
export function routeToHash(r: Route): string {
  const base = r.projectID ? `#${projectPath(r.projectID)}` : "";
  const sep = base ? "/" : "/";
  switch (r.name) {
    case "projects":
      return "#/projects";
    case "overview":
      return `${base}${sep}overview`;
    case "blast":
      return `${base}${sep}blast-radius`;
    case "pipeline":
      return `${base}${sep}pipeline${r.pass ? `/${r.pass}` : ""}`;
    case "layer": {
      const params: string[] = [];
      if (r.view) params.push(`view=${r.view}`);
      if (r.fileIndex != null) params.push(`fileIndex=${r.fileIndex}`);
      const q = params.length ? `?${params.join("&")}` : "";
      return `${base}${sep}layers/${r.layerId}${q}${r.line ? `#L${r.line}` : ""}`;
    }
    case "files": {
      const params: string[] = [];
      if (r.file) params.push(`file=${encodeURIComponent(r.file)}`);
      const q = params.length ? `?${params.join("&")}` : "";
      return `${base}${sep}files${q}${r.line ? `#L${r.line}` : ""}`;
    }
    case "comments":
      return `${base}${sep}comments`;
    case "history":
      return `${base}${sep}history`;
  }
}

/** The browser path of a project's pages, without the page. */
export function projectPath(id: string): string {
  return id.includes("/") ? `/${id}` : `/project/${id}`;
}

// A readable ID may itself contain words such as "files", so the page is
// matched at the end of the route.
// GitHub IDs are matched exactly, so the GitHub browser's own paths
// (…/pull/3/files) are not taken for projects.
const SLUG_ROUTE =
  /^(gh\/[^/?]+\/[^/?]+(?:\/tree\/[^?]+?|\/pulls\/\d+(?:~\d+)?)?|(?:gl|bb|git|local)\/[^?]+?)\/((?:overview|blast-radius|comments|history|files|pipeline(?:\/(?:layers|describe|security|review|diagrams))?|layers\/\d+)(?:\?.*)?)$/;
// A pull request's address with no page opens its overview.
const BARE_PULL = /^gh\/[^/?]+\/[^/?]+\/pulls\/\d+(?:~\d+)?$/;

function splitProject(h: string): { projectID?: string; rest: string } {
  const slug = h.match(SLUG_ROUTE);
  if (slug) return { projectID: slug[1], rest: slug[2] };
  if (BARE_PULL.test(h)) return { projectID: h, rest: "" };
  const hashed = h.match(/^project\/([^/]+)\/?(.*)$/);
  return hashed ? { projectID: hashed[1], rest: hashed[2] } : { rest: h };
}

export function projectsHash(): string {
  return "#/projects";
}

export function parseHash(hash: string): Route {
  const full = splitSettings(hash).base.replace(/^#\/?/, "");
  const fragment = full.match(/#L(\d+)$/);
  const h = full.replace(/#L\d+$/, "");
  const target = fragment ? Number(fragment[1]) : undefined;
  if (h === "projects" || h.startsWith("projects?")) return { name: "projects" };
  const { projectID, rest } = splitProject(h);
  // Any other gh/ path is the GitHub browser on the projects page.
  if (!projectID && h.startsWith("gh/")) return { name: "projects" };

  if (rest === "" || rest.startsWith("overview")) return { name: "overview", projectID };
  if (rest.includes("blast-radius")) return { name: "blast", projectID };
  if (rest === "pipeline" || rest.startsWith("pipeline/")) {
    const seg = rest.split("/")[1] ?? "";
    const pass = ["layers", "describe", "security", "review", "diagrams"].includes(seg) ? seg : undefined;
    return { name: "pipeline", pass, projectID };
  }
  if (rest === "comments") return { name: "comments", projectID };
  if (rest === "history") return { name: "history", projectID };
  if (rest === "files" || rest.startsWith("files?")) {
    const params = new URLSearchParams(rest.split("?")[1] ?? "");
    const line = params.get("line");
    return {
      name: "files",
      file: params.get("file") ?? undefined,
      line: target ?? (line ? Number(line) : undefined),
      projectID,
    };
  }
  const m = rest.match(/layers\/(\d+)/);
  if (m) {
    const layerId = Number(m[1]);
    const query = rest.split("?")[1] ?? "";
    const params = new URLSearchParams(query);
    const view = params.get("view");
    const file = params.get("file");
    // URLSearchParams.get already percent-decodes values (incl. %2F), so do
    // NOT decode again — a second decode corrupts names containing "%".
    if (view === "files") {
      const line = params.get("line");
      return { name: "files", file: file ?? undefined, line: target ?? (line ? Number(line) : undefined), projectID };
    }
    if (view === "diagrams") return { name: "layer", layerId, view: "diagrams", projectID };
    const fileIndex = params.get("fileIndex");
    return {
      name: "layer",
      layerId,
      fileIndex: fileIndex != null ? Number(fileIndex) : undefined,
      line: target,
      projectID,
    };
  }
  return { name: "overview", projectID };
}
