import type { LayerFile, ReviewFinding } from "../../types";

// ---------- risk-first review plan ----------
//
// Pure, deterministic ordering + filtering for the Files view. Everything
// here is a heuristic to decide what a reviewer sees first — never a verdict
// and never an approval. Mechanical changes are grouped, not hidden: they
// stay reachable through an explicit expand and are never marked reviewed
// automatically.

export type RiskLevel = "high" | "medium" | "low";
export type RiskBucket = RiskLevel | "mechanical";
export type RiskFilter = "all" | RiskBucket;

export type MechanicalKind =
  | "lockfile"
  | "snapshot"
  | "minified"
  | "vendored"
  | "generated"
  | "whitespace"
  | "rename";

export interface MechanicalInfo {
  kind: MechanicalKind;
  label: string;
}

export interface RiskAssessment {
  level: RiskLevel;
  score: number;
  reasons: string[];
}

export interface PlannedFile {
  file: LayerFile;
  risk: RiskAssessment;
  /** Present only when the file is safe to fold into the mechanical group. */
  mechanical: MechanicalInfo | null;
  bucket: RiskBucket;
  findingCount: number;
}

export interface MechanicalBreakdown {
  label: string;
  count: number;
}

export interface MechanicalGroup {
  files: PlannedFile[];
  count: number;
  added: number;
  deleted: number;
  breakdown: MechanicalBreakdown[];
}

export interface RiskCounts {
  all: number;
  high: number;
  medium: number;
  low: number;
  mechanical: number;
}

export interface ReviewPlan {
  /** Non-mechanical files in risk-first order, then mechanical files by path. */
  ordered: PlannedFile[];
  mechanical: MechanicalGroup | null;
  counts: RiskCounts;
}

export interface FilteredPlan {
  nonMechanical: PlannedFile[];
  mechanical: MechanicalGroup | null;
  /** Counts over the path-filtered set before applying the risk bucket. */
  counts: RiskCounts;
}

const LOCKFILES = new Set([
  "package-lock.json",
  "npm-shrinkwrap.json",
  "yarn.lock",
  "pnpm-lock.yaml",
  "bun.lock",
  "bun.lockb",
  "go.sum",
  "cargo.lock",
  "poetry.lock",
  "pipfile.lock",
  "gemfile.lock",
  "composer.lock",
  "flake.lock",
  "uv.lock",
  "podfile.lock",
  "packages.lock.json",
  "paket.lock",
  "mix.lock",
  "pubspec.lock",
  "gradle.lockfile",
]);

const VENDORED_DIRS = new Set([
  "vendor",
  "node_modules",
  "third_party",
  "third-party",
  "external",
]);

const GENERATED_DIRS = new Set([
  "dist",
  "build",
  "out",
  "coverage",
  "generated",
  "__generated__",
  ".next",
  "target",
]);

const GENERATED_SUFFIXES = [
  ".pb.go",
  ".pb.ts",
  ".g.dart",
  ".freezed.dart",
  ".designer.cs",
  ".generated.ts",
  ".generated.tsx",
  ".generated.js",
  ".generated.go",
  ".gen.go",
  ".min.js",
  ".min.css",
  ".min.mjs",
  ".min.cjs",
  ".map",
  ".snap",
];

const SENSITIVE_SEGMENTS = new Set([
  "auth",
  "authn",
  "authz",
  "authentication",
  "authorization",
  "login",
  "signin",
  "signup",
  "oauth",
  "sso",
  "session",
  "sessions",
  "token",
  "tokens",
  "secret",
  "secrets",
  "crypto",
  "encryption",
  "password",
  "passwords",
  "billing",
  "payment",
  "payments",
  "checkout",
  "invoice",
  "invoices",
  "subscription",
  "subscriptions",
  "permission",
  "permissions",
  "role",
  "roles",
  "access",
  "iam",
  "rbac",
  "acl",
  "admin",
  "migration",
  "migrations",
  "schema",
  "schemas",
  "database",
  "db",
  "security",
  "infra",
  "infrastructure",
  "terraform",
  "k8s",
  "kubernetes",
  "deploy",
  "deployments",
  "ci",
  "cd",
  "workflow",
  "workflows",
]);

const SENSITIVE_FILES = [
  /^dockerfile$/,
  /^docker-compose.*$/,
  /^compose\.ya?ml$/,
  /^\.env.*$/,
  /^.*\.sql$/,
  /^go\.mod$/,
  /^package\.json$/,
  /^requirements.*\.txt$/,
  /^pyproject\.toml$/,
  /^cargo\.toml$/,
  /^pom\.xml$/,
  /^build\.gradle.*$/,
  /^nginx\.conf$/,
  /^.*\.(pem|key)$/,
];

function pathParts(path: string): { base: string; dirs: string[] } {
  const lower = path.toLowerCase();
  const segments = lower.split("/").filter(Boolean);
  const base = segments[segments.length - 1] ?? lower;
  return { base, dirs: segments.slice(0, -1) };
}

/** Classify a file as repetitive/mechanical from its path or content shape. */
export function mechanicalReason(file: LayerFile): MechanicalInfo | null {
  if (file.whitespaceOnly) return { kind: "whitespace", label: "Whitespace only" };
  if (file.status === "renamed" && file.added === 0 && file.deleted === 0) {
    return { kind: "rename", label: "Rename only" };
  }
  const { base, dirs } = pathParts(file.path);
  const inDir = (set: Set<string>) => dirs.some((d) => set.has(d));
  const inSnapshots = dirs.includes("__snapshots__") || base.endsWith(".snap");

  if (LOCKFILES.has(base) || base.endsWith(".lock")) {
    return { kind: "lockfile", label: "Dependency lockfile" };
  }
  if (inSnapshots) return { kind: "snapshot", label: "Snapshot" };
  if (base.endsWith(".min.js") || base.endsWith(".min.css") || base.endsWith(".map")) {
    return { kind: "minified", label: "Minified or source map" };
  }
  if (inDir(VENDORED_DIRS)) return { kind: "vendored", label: "Vendored code" };
  if (
    inDir(GENERATED_DIRS) ||
    GENERATED_SUFFIXES.some((s) => base.endsWith(s)) ||
    base.startsWith("zz_generated.") ||
    base.startsWith("zz_generated_")
  ) {
    return { kind: "generated", label: "Generated file" };
  }
  return null;
}

function segmentIsSensitive(seg: string): boolean {
  if (SENSITIVE_SEGMENTS.has(seg)) return true;
  const tokens = seg.split(/[._-]+/).filter(Boolean);
  return tokens.some((t) => SENSITIVE_SEGMENTS.has(t));
}

/** Paths where an otherwise small edit deserves human judgment. */
export function sensitivePath(path: string): boolean {
  const lower = path.toLowerCase();
  if (lower.startsWith(".github/") || lower.includes("/.github/")) return true;
  const segments = lower.split("/").filter(Boolean);
  const base = segments[segments.length - 1] ?? lower;
  if (base.startsWith(".env")) return true;
  if (SENSITIVE_FILES.some((re) => re.test(base))) return true;
  return segments.some(segmentIsSensitive);
}

const FINDING_WEIGHT: Record<string, number> = {
  critical: 100,
  major: 60,
  minor: 30,
  trivial: 10,
};

function plural(n: number, one: string, many = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`;
}

/**
 * Score a file's risk signals. Findings dominate; sensitive paths, summary
 * severities, deletions and change size add context. The result is only used
 * for ordering and filtering.
 */
export function assessRisk(
  file: LayerFile,
  findings: ReviewFinding[] = [],
): RiskAssessment {
  let score = 0;
  const reasons: string[] = [];

  const findingCounts: Record<string, number> = {};
  for (const f of findings) {
    const sev = (f.severity ?? "").toLowerCase();
    findingCounts[sev] = (findingCounts[sev] ?? 0) + 1;
    score += FINDING_WEIGHT[sev] ?? 15;
  }
  for (const sev of ["critical", "major", "minor", "trivial"]) {
    const n = findingCounts[sev] ?? 0;
    if (n > 0) reasons.push(plural(n, `${sev} finding`));
  }

  let highSummaries = 0;
  let mediumSummaries = 0;
  let lowSummaries = 0;
  for (const s of file.hunkSummaries ?? []) {
    const sev = (s.severity ?? "").toLowerCase();
    if (sev === "high") highSummaries++;
    else if (sev === "medium") mediumSummaries++;
    else lowSummaries++;
  }
  score += highSummaries * 35 + mediumSummaries * 15 + (lowSummaries > 0 ? 5 : 0);
  if (highSummaries > 0) {
    reasons.push(plural(highSummaries, "high-attention hunk"));
  }
  if (mediumSummaries > 0) {
    reasons.push(plural(mediumSummaries, "medium-attention hunk"));
  }

  if (sensitivePath(file.path)) {
    score += 25;
    reasons.push("Sensitive area");
  }

  if (file.status === "deleted") {
    score += 15;
    reasons.push("Deletes file");
  } else if (file.status === "renamed") {
    score += 10;
    reasons.push("Renamed file");
  }

  const changed = (file.added ?? 0) + (file.deleted ?? 0);
  if (changed > 300) {
    score += 25;
    reasons.push(`Large change (+${file.added} −${file.deleted})`);
  } else if (changed > 80) {
    score += 15;
    reasons.push(`Broad change (+${file.added} −${file.deleted})`);
  }

  if (reasons.length === 0) reasons.push("No specific risk signals");

  const level: RiskLevel = score >= 50 ? "high" : score >= 20 ? "medium" : "low";
  return { level, score, reasons };
}

function assessFile(file: LayerFile, findings: ReviewFinding[]): PlannedFile {
  const risk = assessRisk(file, findings);
  const baseMechanical = mechanicalReason(file);
  const hasFindings = findings.length > 0;
  const hasNotableSummary = (file.hunkSummaries ?? []).some(
    (s) => (s.severity ?? "").toLowerCase() !== "low",
  );
  // Never fold a file carrying findings, notable summaries, or sensitive
  // paths into the mechanical group — it would hide a human-judgment signal.
  const mechanical =
    baseMechanical && !hasFindings && !hasNotableSummary && !sensitivePath(file.path)
      ? baseMechanical
      : null;
  return {
    file,
    risk,
    mechanical,
    bucket: mechanical ? "mechanical" : risk.level,
    findingCount: findings.length,
  };
}

function compareRiskFirst(a: PlannedFile, b: PlannedFile): number {
  if (b.risk.score !== a.risk.score) return b.risk.score - a.risk.score;
  if (b.findingCount !== a.findingCount) return b.findingCount - a.findingCount;
  const churnA = (a.file.added ?? 0) + (a.file.deleted ?? 0);
  const churnB = (b.file.added ?? 0) + (b.file.deleted ?? 0);
  if (churnB !== churnA) return churnB - churnA;
  return a.file.path.localeCompare(b.file.path);
}

export function groupMechanical(files: PlannedFile[]): MechanicalGroup | null {
  if (files.length === 0) return null;
  const counts = new Map<string, number>();
  let added = 0;
  let deleted = 0;
  for (const p of files) {
    added += p.file.added ?? 0;
    deleted += p.file.deleted ?? 0;
    const label = p.mechanical?.label ?? "Mechanical";
    counts.set(label, (counts.get(label) ?? 0) + 1);
  }
  const breakdown = [...counts.entries()]
    .map(([label, count]) => ({ label, count }))
    .sort((a, b) => b.count - a.count || a.label.localeCompare(b.label));
  return {
    files: [...files].sort((a, b) => a.file.path.localeCompare(b.file.path)),
    count: files.length,
    added,
    deleted,
    breakdown,
  };
}

function countsOf(plans: PlannedFile[]): RiskCounts {
  const counts: RiskCounts = { all: plans.length, high: 0, medium: 0, low: 0, mechanical: 0 };
  for (const p of plans) counts[p.bucket]++;
  return counts;
}

/** Build the deterministic risk-first plan for the Files view. */
export function buildReviewPlan(
  files: LayerFile[],
  findings: ReviewFinding[] = [],
): ReviewPlan {
  const byFile = new Map<string, ReviewFinding[]>();
  for (const f of findings) {
    const list = byFile.get(f.file);
    if (list) list.push(f);
    else byFile.set(f.file, [f]);
  }
  const planned = files.map((file) => assessFile(file, byFile.get(file.path) ?? []));
  const nonMechanical = planned
    .filter((p) => p.bucket !== "mechanical")
    .sort(compareRiskFirst);
  const mechanicalFiles = planned
    .filter((p) => p.bucket === "mechanical")
    .sort((a, b) => a.file.path.localeCompare(b.file.path));
  const mechanical = groupMechanical(mechanicalFiles);
  const ordered = [...nonMechanical, ...mechanicalFiles];
  return { ordered, mechanical, counts: countsOf(ordered) };
}

/**
 * Word-by-word ordered path match: each whitespace-separated token must match
 * the start of a path segment, consumed left to right.
 */
export function matchesPathQuery(path: string, query: string): boolean {
  const tokens = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (tokens.length === 0) return true;
  const segs = path.toLowerCase().split("/");
  let i = 0;
  for (const token of tokens) {
    let j = i;
    while (j < segs.length && !segs[j].startsWith(token)) j++;
    if (j >= segs.length) return false;
    i = j + 1;
  }
  return true;
}

export function applyFilters(
  plan: ReviewPlan,
  query: string,
  risk: RiskFilter,
): FilteredPlan {
  const matching = plan.ordered.filter((p) => matchesPathQuery(p.file.path, query));
  const counts = countsOf(matching);
  const nonMechanical = matching.filter(
    (p) => p.bucket !== "mechanical" && (risk === "all" || p.bucket === risk),
  );
  const mechanicalFiles = matching.filter((p) => p.bucket === "mechanical");
  const mechanical =
    risk === "all" || risk === "mechanical" ? groupMechanical(mechanicalFiles) : null;
  return { nonMechanical, mechanical, counts };
}

/** All filtered files in navigation order (mechanical included while collapsed). */
export function navigationFiles(filtered: FilteredPlan): PlannedFile[] {
  return [...filtered.nonMechanical, ...(filtered.mechanical?.files ?? [])];
}

/** Files actually mounted in the scroll: mechanical only after explicit expand. */
export function renderedFiles(
  filtered: FilteredPlan,
  mechanicalOpen: boolean,
): PlannedFile[] {
  return [
    ...filtered.nonMechanical,
    ...(mechanicalOpen ? (filtered.mechanical?.files ?? []) : []),
  ];
}
