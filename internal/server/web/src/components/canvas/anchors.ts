import type { CanvasRow } from "./rows";

// ---------- comment / finding anchor resolution ----------
//
// The diff card maps files by line number, and a multi-line comment is
// indexed under every line in its range (startLine..endLine). Anchoring each
// map entry directly under the matching row would therefore duplicate the
// same discussion down the whole range. This module resolves each comment
// once — under the last rendered line of its range (the same "discussion opens
// immediately below the last selected line" rule as the composer) — and
// anchors findings at their exact changed line, trying the new side first and
// falling back to the old side for deletions not claimed by an added line.
//
// It scans the row model once for only the line numbers that carry overlays,
// keeping memory proportional to the number of comments/findings rather than
// the file length (huge files can have hundreds of thousands of rows).

export interface CommentLike {
  id: string;
  startLine: number;
  endLine: number;
  resolved?: boolean;
}

export interface FindingLike {
  id: string;
  line?: number;
}

export interface AnchorBucket<C, F> {
  comments: C[];
  findings: F[];
}

export interface CommentRange {
  /** Inclusive old/new line bounds of the comment range. */
  start: number;
  end: number;
}

export interface AnchorResult<C, F> {
  byRow: Map<number, AnchorBucket<C, F>>;
  composerRow: number;
  /** Unresolved comment ranges, for the subtle thread tint on code rows. */
  ranges: CommentRange[];
}

export interface ComposerAnchor {
  kind: "add" | "del";
  line: number;
  /** Optional last line of a range selection. */
  endLine?: number;
}

function rowNumber(value: number | undefined): number {
  return typeof value === "number" && Number.isFinite(value) && value > 0 ? value : 0;
}

function bucketFor<C, F>(
  buckets: Map<number, AnchorBucket<C, F>>,
  row: number,
): AnchorBucket<C, F> {
  let bucket = buckets.get(row);
  if (!bucket) {
    bucket = { comments: [], findings: [] };
    buckets.set(row, bucket);
  }
  return bucket;
}

/** Resolve every comment/finding in the canvas maps to its single anchor row.
 * `commentsByLine` follows the existing contract (comments may be indexed
 * under every line in their range); duplicates are deduped by id. */
export function resolveAnchors<C extends CommentLike, F extends FindingLike>(
  rows: CanvasRow[],
  commentsByLine: Map<number, C[]>,
  findingsByLine: Map<number, F[]>,
  addNewNos: Set<number>,
  composer?: ComposerAnchor | null,
): AnchorResult<C, F> {
  const comments: C[] = [];
  const seenComments = new Set<string>();
  for (const list of commentsByLine.values()) {
    for (const c of list) {
      if (!c || seenComments.has(c.id)) continue;
      seenComments.add(c.id);
      comments.push(c);
    }
  }
  const findings: F[] = [];
  const seenFindings = new Set<string>();
  for (const list of findingsByLine.values()) {
    for (const f of list) {
      if (!f || seenFindings.has(f.id)) continue;
      seenFindings.add(f.id);
      findings.push(f);
    }
  }
  if (comments.length === 0 && findings.length === 0 && !composer) {
    return { byRow: new Map(), composerRow: -1, ranges: [] };
  }

  const composerTarget = composer
    ? Math.max(rowNumber(composer.line), rowNumber(composer.endLine))
    : 0;

  // Only lines that actually carry an overlay need row lookups.
  const needed = new Set<number>();
  for (const c of comments) {
    const a = rowNumber(c.startLine);
    const b = rowNumber(c.endLine);
    if (a > 0) needed.add(a);
    if (b > 0) needed.add(b);
  }
  for (const f of findings) {
    const line = rowNumber(f.line);
    if (line > 0) needed.add(line);
  }
  if (composerTarget > 0) needed.add(composerTarget);

  const newRows = new Map<number, number>();
  const oldRows = new Map<number, number>();
  const delRows = new Map<number, number>();
  for (let i = 0; i < rows.length; i++) {
    const row = rows[i];
    if (!row || row.kind === "collapsed") continue;
    const hasRight = row.right !== undefined;
    const right = row.right;
    let newNo = 0;
    if (hasRight) {
      if (right && (right.kind === "add" || right.kind === "ctx")) newNo = rowNumber(right.newNo);
      else if (row.kind === "add" || row.kind === "ctx") newNo = rowNumber(row.newNo);
    } else if (row.kind === "add" || row.kind === "ctx") {
      newNo = rowNumber(row.newNo);
    }
    if (newNo > 0 && needed.has(newNo) && !newRows.has(newNo)) newRows.set(newNo, i);
    // Old-side line rendered by this row (left cell in split mode).
    const oldNo = row.kind === "del" || row.kind === "ctx" ? rowNumber(row.oldNo) : 0;
    if (oldNo > 0 && needed.has(oldNo)) {
      if (!oldRows.has(oldNo)) oldRows.set(oldNo, i);
      if (row.kind === "del" && !delRows.has(oldNo)) delRows.set(oldNo, i);
    }
  }

  const rowForLine = (line: number): number => {
    if (line <= 0) return -1;
    const n = newRows.get(line);
    if (n !== undefined) return n;
    if (!addNewNos.has(line)) {
      const o = oldRows.get(line);
      if (o !== undefined) return o;
    }
    return -1;
  };

  /** Last rendered line inside [lo, hi] when neither endpoint maps to a row
   * (e.g. the range ends in a collapsed bar). */
  const lastRenderedInRange = (lo: number, hi: number): number => {
    let bestRow = -1;
    let bestLine = -1;
    for (let i = 0; i < rows.length; i++) {
      const row = rows[i];
      if (!row || row.kind === "collapsed") continue;
      const hasRight = row.right !== undefined;
      const right = row.right;
      let newNo = 0;
      if (hasRight) {
        if (right && (right.kind === "add" || right.kind === "ctx")) newNo = rowNumber(right.newNo);
        else if (row.kind === "add" || row.kind === "ctx") newNo = rowNumber(row.newNo);
      } else if (row.kind === "add" || row.kind === "ctx") {
        newNo = rowNumber(row.newNo);
      }
      if (newNo >= lo && newNo <= hi && newNo > bestLine) {
        bestLine = newNo;
        bestRow = i;
      }
      const oldNo = row.kind === "del" || row.kind === "ctx" ? rowNumber(row.oldNo) : 0;
      if (oldNo >= lo && oldNo <= hi && oldNo > bestLine && !addNewNos.has(oldNo)) {
        bestLine = oldNo;
        bestRow = i;
      }
    }
    return bestRow;
  };

  const buckets = new Map<number, AnchorBucket<C, F>>();
  const ranges: CommentRange[] = [];

  for (const c of comments) {
    const a = rowNumber(c.startLine);
    const b = rowNumber(c.endLine);
    const lo = Math.min(a || b, b || a);
    const hi = Math.max(a, b);
    if (hi <= 0) continue;
    let row = rowForLine(hi);
    if (row < 0) row = rowForLine(lo);
    if (row < 0) row = lastRenderedInRange(lo, hi);
    if (row < 0) continue;
    bucketFor(buckets, row).comments.push(c);
    if (hi > lo && !c.resolved) ranges.push({ start: lo, end: hi });
  }

  for (const f of findings) {
    // Findings keyed by line are also present in the map key; the map key is
    // the fallback when the object omits `line`.
    let line = rowNumber(f.line);
    if (line <= 0) {
      for (const [key, list] of findingsByLine) {
        if (list.includes(f)) {
          line = rowNumber(key);
          break;
        }
      }
    }
    const row = rowForLine(line);
    if (row < 0) continue;
    bucketFor(buckets, row).findings.push(f);
  }

  // Sort anchors top-to-bottom so overlay blocks render in row order.
  const byRow = new Map<number, AnchorBucket<C, F>>();
  for (const row of [...buckets.keys()].sort((a, b) => a - b)) {
    byRow.set(row, buckets.get(row)!);
  }

  let composerRow = -1;
  if (composer && composerTarget > 0) {
    composerRow =
      composer.kind === "del"
        ? delRows.get(composerTarget) ?? rowForLine(composerTarget)
        : rowForLine(composerTarget);
  }

  return { byRow, composerRow, ranges };
}

/** Line numbers rendered by one row (both sides in split mode). */
export function rowLineNumbers(row: CanvasRow): number[] {
  if (row.kind === "collapsed") return [];
  const out: number[] = [];
  if (row.right !== undefined) {
    if (row.right.kind === "add" || row.right.kind === "ctx") {
      const n = rowNumber(row.right.newNo);
      if (n > 0) out.push(n);
    } else if (row.kind === "add" || row.kind === "ctx") {
      const n = rowNumber(row.newNo);
      if (n > 0) out.push(n);
    }
    if (row.kind === "del" || row.kind === "ctx") {
      const n = rowNumber(row.oldNo);
      if (n > 0) out.push(n);
    }
    return out;
  }
  if (row.kind === "add" || row.kind === "ctx" || row.kind === "del") {
    const n = rowNumber(row.kind === "del" ? row.oldNo : row.newNo);
    if (n > 0) out.push(n);
  }
  return out;
}

/** Whether any side of the row falls inside an unresolved comment range. */
export function rowInRanges(row: CanvasRow, ranges: CommentRange[]): boolean {
  if (ranges.length === 0) return false;
  const lines = rowLineNumbers(row);
  for (const line of lines) {
    for (const r of ranges) {
      if (line >= r.start && line <= r.end) return true;
    }
  }
  return false;
}
