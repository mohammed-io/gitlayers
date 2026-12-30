import type { LayerFile } from "../../types";
import type { HunkItem } from "../../lib/feedback-evidence";
import { detectSensitivity } from "../../components/canvas/sensitive.ts";
import { parseHunks, type ParsedHunk, type ParsedRow } from "../files/parseDiff.ts";

export function gesture(dx: number, dy: number, width: number) {
  if (Math.abs(dx) < Math.max(64, Math.min(132, width * .24)) ||
      Math.abs(dx) < Math.abs(dy) * 1.8) return null;
  return dx > 0 ? "approved" : "rejected";
}

export function cardsFor(files: LayerFile[]) {
  return files.flatMap(file => (file.diff || "").split(/(?=^@@ -\d+)/m).flatMap(diff => {
    const header = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,(\d+))? @@/.exec(diff);
    if (!header) return [];
    const start = Number(header[2]);
    const end = start + Math.max(0, Number(header[3] ?? 1) - 1);
    let old = Number(header[1]), next = start;
    let firstAdd = 0, firstDel = 0, lastAdd = 0, lastDel = 0, added = 0, deleted = 0;
    for (const row of diff.split("\n")) {
      if (row[0] === "+") { firstAdd ||= next; lastAdd = next++; added++; }
      if (row[0] === "-") { firstDel ||= old; lastDel = old++; deleted++; }
      if (row[0] === " ") { old++; next++; }
    }
    if (!firstAdd && !firstDel) return [];
    const summary = file.hunkSummaries?.find(s => s.start <= end && s.end >= start);
    return [{ path: file.path, diff, header:diff.split("\n",1)[0].trimEnd(), start, end, summary,
      line: firstAdd || firstDel, endLine: lastAdd || lastDel, added, deleted,
      kind: firstAdd ? "add" as const : "del" as const }];
  }));
}

export type ReviewCard = ReturnType<typeof cardsFor>[number];

export function reviewPosition(completed: number, previous: number | null) {
  const index = Math.max(0, Math.min(previous ?? completed, completed));
  return { index, browsing: index < completed, canGoBack: index > 0 };
}

export function resumeQueue(cards: ReturnType<typeof matchCards>) {
  const done = cards.filter(c => c.stored?.decision);
  return {
    cards: [...done, ...cards.filter(c => !c.stored?.decision)],
    history: done.map(c => c.stored?.decision?.decision === "approve" ? "approved" as const : "rejected" as const),
  };
}

export function explainCard(card:ReviewCard) {
  const checks = {
    secret:"Check how credentials are handled and whether they could appear in logs.",
    security:"Check who gains access and what happens when access is denied.",
    data:"Check the destination and which fields leave the application.",
    mutation:"Check the updated state when this operation runs twice.",
  };
  const kinds = new Set<keyof typeof checks>();
  const prose = /\.(?:mdx?|txt|rst|adoc)$/i.test(card.path);
  for (const row of prose ? [] : card.diff.split("\n")) {
    if ((row[0] === "+" || row[0] === "-") && !/^\s*(?:\/\/|#|\*|import\b)/.test(row.slice(1))) {
      for (const kind of detectSensitivity(row.slice(1))) kinds.add(kind);
    }
  }
  return {
    checks:(Object.keys(checks) as (keyof typeof checks)[]).filter(k=>kinds.has(k)).map(k=>checks[k]),
  };
}

export function matchCards(cards: ReviewCard[], hunks: HunkItem[]) {
  const lookup = new Map(hunks.map(h => [`${h.filePath}\0${h.header.trimEnd()}`,h]));
  return cards.map(card => ({
    ...card,
    stored: lookup.get(`${card.path}\0${card.header}`),
  }));
}

// ---------- swipe hunk windowing (wider context around one hunk) ----------

/** Lines of surrounding context kept on each side of the card's changes. */
export const HUNK_WINDOW_CONTEXT = 8;

/** Stable row identity shared with CanvasDiffView's dimming prop. */
export function rowKey(oldNo: number, newNo: number): string {
  return `${oldNo}:${newNo}`;
}

export interface HunkWindow {
  /** Unified diff for the visible window (one parsed hunk). */
  diff: string;
  /** `oldNo:newNo` keys of rows that belong to the card's own hunk. */
  cardRows: Set<string>;
}

export function cardRowKeys(diff: string): Set<string> {
  const keys = new Set<string>();
  for (const hunk of parseHunks(diff)) {
    for (const row of hunk.rows) keys.add(rowKey(row.oldNo, row.newNo));
  }
  return keys;
}

function sameRow(a: ParsedRow, b: ParsedRow): boolean {
  return a.kind === b.kind && a.oldNo === b.oldNo && a.newNo === b.newNo;
}

function findRows(haystack: ParsedRow[], needle: ParsedRow[]): number {
  if (needle.length === 0 || needle.length > haystack.length) return -1;
  outer: for (let start = 0; start + needle.length <= haystack.length; start++) {
    for (let i = 0; i < needle.length; i++) {
      if (!sameRow(haystack[start + i], needle[i])) continue outer;
    }
    return start;
  }
  return -1;
}

function windowHeader(hunk: ParsedHunk, start: number, end: number): string {
  let oldCursor = hunk.oldStart;
  let newCursor = hunk.newStart;
  for (let i = 0; i < start; i++) {
    const row = hunk.rows[i];
    if (row.kind !== "add") oldCursor++;
    if (row.kind !== "del") newCursor++;
  }
  let oldCount = 0;
  let newCount = 0;
  for (let i = start; i < end; i++) {
    const row = hunk.rows[i];
    if (row.kind !== "add") oldCount++;
    if (row.kind !== "del") newCount++;
  }
  return `@@ -${oldCursor},${oldCount} +${newCursor},${newCount} @@`;
}

/**
 * Cut a window of about HUNK_WINDOW_CONTEXT context lines around the card's
 * first..last changed line out of a wider diff for the same file. The card's
 * own rows stay clear of dimming; extra context and neighbouring hunks'
 * changes are outside cardRows. When the wide diff is missing or the card's
 * original rows no longer appear at the same line numbers, fall back to the
 * card's original hunk untouched.
 */
export function hunkWindow(
  card: { diff: string },
  wideDiff: string | null | undefined,
): HunkWindow {
  const originalKeys = cardRowKeys(card.diff);
  const fallback: HunkWindow = { diff: card.diff, cardRows: originalKeys };
  if (!wideDiff || !wideDiff.trim()) return fallback;
  const original = parseHunks(card.diff)[0];
  if (!original || original.rows.length === 0) return fallback;
  const wide = parseHunks(wideDiff);
  let matched: { hunk: ParsedHunk; start: number } | null = null;
  for (const hunk of wide) {
    const start = findRows(hunk.rows, original.rows);
    if (start >= 0) {
      matched = { hunk, start };
      break;
    }
  }
  if (!matched) return fallback;
  const { hunk, start } = matched;
  const end = start + original.rows.length;
  let firstChanged = -1;
  let lastChanged = -1;
  for (let i = start; i < end; i++) {
    if (hunk.rows[i].kind === "ctx") continue;
    if (firstChanged < 0) firstChanged = i;
    lastChanged = i;
  }
  if (firstChanged < 0) return fallback;
  const lo = Math.max(0, Math.min(start, firstChanged - HUNK_WINDOW_CONTEXT));
  const hi = Math.min(hunk.rows.length, Math.max(end, lastChanged + 1 + HUNK_WINDOW_CONTEXT));
  const lines = [windowHeader(hunk, lo, hi)];
  for (const row of hunk.rows.slice(lo, hi)) {
    const prefix = row.kind === "add" ? "+" : row.kind === "del" ? "-" : " ";
    lines.push(prefix + row.text);
  }
  return { diff: lines.join("\n") + "\n", cardRows: originalKeys };
}
