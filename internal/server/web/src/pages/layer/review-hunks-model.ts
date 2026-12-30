import type { HunkSummary, LayerFile } from "../../types";
import type { HunkItem, HunkRisk } from "../../lib/feedback-evidence";

// Pure view-model helpers for the review canvas: hunk explanations shared by
// the top layer explanation, the right-hand hunk rail, and node tests.

export type SeverityWord = "critical" | "high" | "medium" | "low" | "none";

export type HunkRiskItem = HunkRisk;
export type ReviewHunkItem = HunkItem;

/** One explanation card / linked hunk shared across the review canvas. */
export interface HunkEntry {
  key: string;
  filePath: string;
  start: number;
  end: number;
  /** The changed lines, set once the diff is known; see changedRange. */
  changed?: { start: number; end: number };
  explanation: string;
  title: string;
  body: string;
  needsHumanReview: boolean;
  severity: SeverityWord;
  risks: HunkRiskItem[];
  source: "session" | "summary";
}

const SEVERITY_RANK: Record<SeverityWord, number> = {
  none: 0,
  low: 1,
  medium: 2,
  high: 3,
  critical: 4,
};

export function normalizeSeverity(value?: string | null): SeverityWord {
  const s = (value ?? "").trim().toLowerCase();
  if (s === "critical" || s === "high" || s === "medium" || s === "low" || s === "none") {
    return s;
  }
  return "none";
}

/** Split a compact summary/explanation into a heading sentence and the rest. */
export function splitExplanation(text: string): { title: string; body: string } {
  const clean = text.trim().replace(/\s+/g, " ");
  if (!clean) return { title: "", body: "" };
  const m = clean.match(/^(.*?[.!?])\s+(.*)$/);
  if (!m) return { title: clean, body: "" };
  return { title: (m[1] ?? "").trim(), body: (m[2] ?? "").trim() };
}

const RISK_KIND_RANK: Record<string, number> = {
  finding: 2,
  security: 2,
  attention: 1,
};

/** Risk items ordered strongest first, concrete evidence before generic. */
export function sortRisks(risks: HunkRiskItem[]): HunkRiskItem[] {
  return risks
    .map((risk, index) => ({
      risk,
      index,
      rank: SEVERITY_RANK[normalizeSeverity(risk.severity)],
      kind: RISK_KIND_RANK[risk.kind] ?? 0,
    }))
    .sort((a, b) => b.rank - a.rank || b.kind - a.kind || a.index - b.index)
    .map((x) => x.risk);
}

function peakRiskSeverity(risks: HunkRiskItem[], fallbackRisk?: string): SeverityWord {
  let peak = normalizeSeverity(fallbackRisk);
  for (const risk of risks) {
    const sev = normalizeSeverity(risk.severity);
    if (SEVERITY_RANK[sev] > SEVERITY_RANK[peak]) peak = sev;
  }
  return peak;
}

function validRange(start: number, end: number): { start: number; end: number } {
  const a = Number.isFinite(start) ? start : 0;
  const b = Number.isFinite(end) ? end : a;
  return a <= b ? { start: a, end: b } : { start: b, end: a };
}

/** Normalize one session hunk into the shared explanation shape. */
export function entryFromReviewHunk(h: ReviewHunkItem): HunkEntry {
  const { start, end } = validRange(h.startLine, h.endLine);
  const risks = sortRisks(Array.isArray(h.risks) ? h.risks : []);
  const severity = peakRiskSeverity(risks, h.risk);
  const explanation = (h.explanation ?? "").trim();
  const split = splitExplanation(explanation);
  const title = split.title || risks[0]?.title?.trim() || "";
  const needsHumanReview = h.requiresAttention === true || risks.some((r) => !!r.question);
  return {
    key: h.id || `${h.filePath}:${start}-${end}`,
    filePath: h.filePath,
    start,
    end,
    explanation,
    title,
    body: split.body,
    needsHumanReview,
    severity,
    risks,
    source: "session",
  };
}

/** Fallback entry from the layer's per-hunk digest (describe pass). */
export function entryFromSummary(
  filePath: string,
  summary: HunkSummary,
  index: number,
): HunkEntry {
  const { start, end } = validRange(summary.start, summary.end);
  const severity = normalizeSeverity(summary.severity);
  const explanation = (summary.text ?? "").trim();
  const split = splitExplanation(explanation);
  return {
    key: `${filePath}#${index}`,
    filePath,
    start,
    end,
    explanation,
    title: split.title,
    body: split.body,
    // A summary severity names no concrete problem, so it asks for nobody.
    needsHumanReview: false,
    severity,
    risks: [],
    source: "summary",
  };
}

export function entriesFromSummaries(files: LayerFile[]): HunkEntry[] {
  const out: HunkEntry[] = [];
  for (const file of files) {
    if (!file.hunkSummaries?.length && file.diff) {
      cardsFor([file]).forEach((card, index) => {
        out.push(entryFromSummary(file.path, {
          start: card.line, end: card.endLine, severity: "",
          // Nothing is made up from line counts: only the Summaries step explains.
          text: "",
        }, index));
      });
      continue;
    }
    (file.hunkSummaries ?? []).forEach((summary, index) => {
      out.push(entryFromSummary(file.path, summary, index));
    });
  }
  return out;
}

/**
 * Session hunks scoped to one layer (or to the files supplied when no layer
 * id is given, e.g. the all-files review view). Hunks without layer
 * enrichment still join by file path.
 */
export function entriesForLayer(
  hunks: ReviewHunkItem[],
  layerId: number | undefined,
  files: LayerFile[],
): HunkEntry[] {
  const filePaths = new Set(files.map((f) => f.path));
  return hunks
    .filter((h) => {
      if (layerId != null && h.layerId != null) return h.layerId === layerId;
      if (filePaths.size > 0) return filePaths.has(h.filePath);
      return layerId == null || h.layerId === layerId;
    })
    .map(entryFromReviewHunk);
}

/**
 * One entry per hunk of the diff on screen. A saved session hunk is attached
 * only when it is that same hunk (file and header): the session's diff can be
 * older than the screen's, and its line ranges would then name other code, so
 * several of them land on one hunk. Files that carry no diff fall back to the
 * session's hunks, then to the layer's summaries.
 */
export function layerEntries(
  hunks: ReviewHunkItem[],
  layerId: number | undefined,
  files: LayerFile[],
): HunkEntry[] {
  const cards = matchCards(cardsFor(files), hunks);
  if (cards.length === 0) {
    const saved = entriesForLayer(hunks, layerId, files);
    return saved.length ? saved : entriesFromSummaries(files);
  }
  return cards.map((card, index) =>
    card.stored
      ? entryFromReviewHunk(card.stored)
      : entryFromSummary(card.path, {
          start: card.line,
          end: card.endLine,
          severity: card.summary?.severity ?? "",
          text: card.summary?.text ?? "",
        }, index),
  );
}

/**
 * The changed lines inside a hunk's range, without the context around them:
 * what a reader is shown and jumped to. The range itself when the file has no
 * diff to read.
 */
export function changedRange(
  files: LayerFile[],
  filePath: string,
  start: number,
  end: number,
): { start: number; end: number } {
  const inside = cardsFor(files.filter((f) => f.path === filePath)).filter(
    (c) => c.start <= end && c.end >= start,
  );
  return inside.length
    ? { start: inside[0].line, end: inside[inside.length - 1].endLine }
    : { start, end };
}

/** Hunks in the order the diff shows them: by file as listed, then by line. */
export function inDiffOrder<E extends { filePath: string; start: number }>(entries: E[], files: { path: string }[]): E[] {
  const at = new Map(files.map((f, i) => [f.path, i]));
  const rank = (e: E) => at.get(e.filePath) ?? files.length;
  return [...entries].sort((a, b) => rank(a) - rank(b) || a.start - b.start);
}

/** `file:start` or `file:start–end` (en dash, full path). */
export function hunkLocation(filePath: string, start: number, end: number): string {
  return start === end
    ? `${filePath}:${start}`
    : `${filePath}:${start}–${end}`;
}

/** Pick the active hunk for a visible diff row (file + new-side line). */
export function pickHunkKey(
  entries: HunkEntry[],
  filePath: string | null | undefined,
  line: number,
): string | null {
  if (!filePath || entries.length === 0) return null;
  const inFile = entries.filter((e) => e.filePath === filePath);
  if (inFile.length === 0) return null;
  const containing = inFile.find((e) => line >= e.start && line <= e.end);
  if (containing) return containing.key;
  let preceding: HunkEntry | null = null;
  for (const entry of inFile) {
    if (entry.start <= line) preceding = entry;
  }
  if (preceding) return preceding.key;
  return inFile[0]?.key ?? null;
}

/** 1-based ordinal of the active hunk in the layer's list, or 0 if absent. */
export function hunkOrdinal(entries: HunkEntry[], key: string | null | undefined): number {
  if (!key) return 0;
  return entries.findIndex((e) => e.key === key) + 1;
}

/** Prev/next hunk with wrap-around; null when there are no hunks. */
export function stepHunkKey(
  entries: HunkEntry[],
  currentKey: string | null | undefined,
  delta: number,
): string | null {
  if (entries.length === 0) return null;
  const at = entries.findIndex((e) => e.key === currentKey);
  let next: number;
  if (at < 0) {
    next = delta < 0 ? entries.length - 1 : 0;
  } else {
    next = (at + delta + entries.length) % entries.length;
  }
  return entries[next]?.key ?? null;
}

export function humanReviewEntries(entries: HunkEntry[]): HunkEntry[] {
  return entries.filter((e) => e.needsHumanReview);
}

function topRisk(entry: HunkEntry): HunkRiskItem | undefined {
  if (entry.risks.length === 0) return undefined;
  return entry.risks[0];
}

/** Short label for a linked human-review hunk (risk title, else summary). */
export function humanReviewLabel(entry: HunkEntry): string {
  return topRisk(entry)?.title?.trim() || entry.title || "Review this hunk";
}

/** Impact sentence shown next to the top "Needs human review" callout. */
export function humanReviewLead(entries: HunkEntry[]): string {
  const attention = humanReviewEntries(entries);
  if (attention.length === 0) return "";
  const risks = sortRisks(attention.flatMap((entry) => entry.risks)).filter(
    (risk) => risk.title?.trim(),
  );
  if (risks[0]) return risks[0].title.trim();
  return attention.length === 1
    ? "1 hunk needs a human decision before approval."
    : `${attention.length} hunks need a human decision before approval.`;
}
import { cardsFor, matchCards } from "./deck.ts";
