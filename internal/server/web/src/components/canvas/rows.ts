// Flat row model for the canvas diff renderer. parseUnifiedDiff's sections
// are rebuilt into one dense array where every row — changed line, context
// line, or collapsed bar — occupies one slot of lineHeight per visual line
// (unified: always one; split: N when a wrapped cell needs N lines). The
// canvas paints any window with offset arithmetic (createRowOffsets) and the
// spacer div sizes the native scrollbar from the summed row heights.
import type { DiffRow, DiffSection } from "../../types";

export type CanvasRowKind = "ctx" | "add" | "del" | "collapsed";

export interface CanvasRow {
  /** Legacy slot offset (index × lineHeight). Ignores wrapped and overlay
   * heights — real row positions come from createRowOffsets. */
  y: number;
  kind: CanvasRowKind;
  oldNo: number;
  newNo: number;
  /** Code text with tabs expanded to 8-column stops (canvas won't). */
  text: string;
  /** collapsed rows: how many unmodified lines the bar stands for. */
  count: number;
  /** Index into the source DiffSection[] this row came from. */
  sectionIndex: number;
  /**
   * Split mode (QALAMIO-51): the RIGHT (new-side) cell. The row's own
   * kind/oldNo/text describe the LEFT (old-side) cell. Absent in unified
   * mode; ctx pairs carry both texts, empty half-sides use kind "empty".
   */
  right?: { kind: CanvasRowKind | "empty"; newNo: number; oldNo: number; text: string };
}

/** Fixed line height: matches the DOM renderer's leading-[22px]. */
export const LINE_HEIGHT = 22;

/** Matches tailwind's font-mono stack; canvas sizes are built from it. */
export const MONO_STACK =
  'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace';

/** 13px code font — the canvas paints code with this. */
const MONO_FONT = `13px ${MONO_STACK}`;

// Design tokens mirrored from tailwind.config.js (diff / ink / txt scales) —
// the canvas cannot read Tailwind classes, so the values live here once.
export const COLORS = {
  bg: "#131316", // bg of the diff card body (ink-900)
  code: "#c9d1d9", // code text color (the old DOM row cell's #c9d1d9)
  gutter: "#6e7681", // line-number text color
  addBg: "#12271a", // diff-addBg
  addBar: "#3fb970", // diff-addBar
  addMarker: "#7ee2a8", // diff-addTxt
  delBg: "#2b1618", // diff-delBg
  delBar: "#e5534b", // diff-delBar
  delMarker: "#f1998f", // diff-delTxt
  collapsedBg: "#17171a", // ink-850 (CollapsedBar bg)
  collapsedBorder: "#26262b", // ink-700 (CollapsedBar border-y)
  collapsedText: "#8b8b94", // txt-lo
  collapsedFaint: "#6b6b74", // txt-faint (chevron)
  cursorBar: "#58a6ff", // keyboard cursor inset bar
  cursorTint: "rgba(88, 166, 255, 0.16)",
  rangeTint: "rgba(88, 166, 255, 0.07)", // shift-selection rows
  threadTint: "rgba(203, 182, 255, 0.07)", // unresolved comment range
} as const;

/** Expand tabs to the next 8-column stop, like `pre` rendering. */
export function expandTabs(text: string, tabSize = 8): string {
  if (!text.includes("\t")) return text;
  let out = "";
  let col = 0;
  for (const ch of text) {
    if (ch === "\t") {
      const next = col + (tabSize - (col % tabSize));
      out += " ".repeat(next - col);
      col = next;
    } else {
      out += ch;
      col++;
    }
  }
  return out;
}

let charWidthCache: number | null = null;

/** Width of one monospace cell, measured once per session via canvas. */
export function charWidth(): number {
  if (charWidthCache != null) return charWidthCache;
  if (typeof document === "undefined") {
    charWidthCache = 7.8; // Menlo 13px advance — non-DOM test env
    return charWidthCache;
  }
  const canvas = document.createElement("canvas");
  const ctx = canvas.getContext("2d");
  if (ctx) {
    ctx.font = MONO_FONT;
    charWidthCache = ctx.measureText("M").width || 7.8;
  } else {
    charWidthCache = 7.8; // Menlo 13px advance — unreachable in practice
  }
  return charWidthCache;
}

/** Drop the cached cell width (web font finished loading after first use). */
export function invalidateCharWidth(): void {
  charWidthCache = null;
}

export interface RowMetrics {
  rows: CanvasRow[];
  /** Fixed per-row height. */
  lineHeight: number;
  /** Total scrollable height: rows.length × lineHeight. */
  totalHeight: number;
  /** Left inset of the code column (gutter width). */
  gutterWidth: number;
  /** Right edge x of the old-number column. */
  oldNumRight: number;
  /** Right edge x of the new-number column. */
  newNumRight: number;
  /** x of the +/-/space marker column. */
  markerX: number;
  /** Full painted content width: at least the container's clientWidth, wider
   * when long lines need native horizontal scrolling. */
  contentWidth: number;
  /** Split mode (QALAMIO-51): x of the old/new divider; 0 in unified. */
  splitMid: number;
  /** Widest rendered code column in px (legacy field, now uncapped). */
  codeBudget: number;
  /** Split mode: visual line count per row (wrapped code). null in unified
   * mode, where every row is exactly one line. */
  lineCounts: number[] | null;
  /** Split mode: code columns per half before a line wraps. 0 in unified. */
  leftCols: number;
  rightCols: number;
}

/** One visual line of a wrapped code cell: [start, end) in expanded columns. */
export interface WrapSegment {
  start: number;
  end: number;
}

/**
 * Split a tab-expanded line into visual lines no wider than `cols` cells.
 * Breaks after the last space in the window when that space sits past the
 * middle (GitHub-like word wrap); otherwise hard-breaks at the column limit.
 * Empty text is one empty line so every row keeps at least one line.
 */
export function wrapSegments(text: string, cols: number): WrapSegment[] {
  const width = Math.max(1, Math.floor(cols));
  const out: WrapSegment[] = [];
  let start = 0;
  while (text.length - start > width) {
    const hardEnd = start + width;
    const space = text.lastIndexOf(" ", hardEnd - 1);
    const end = space > start + width / 2 ? space + 1 : hardEnd;
    out.push({ start, end });
    start = end;
  }
  out.push({ start, end: text.length });
  return out;
}

/** Visual line count for one cell; skips segment allocation when it fits. */
function linesFor(text: string, cols: number): number {
  return text.length <= cols ? 1 : wrapSegments(text, cols).length;
}

/** Pixel height of one row: its wrapped line count × lineHeight. */
export function rowHeightOf(m: RowMetrics, row: number): number {
  return (m.lineCounts?.[row] ?? 1) * m.lineHeight;
}

/**
 * Extra height after each wrapped row (lines beyond the first), keyed like
 * block overlays so createRowOffsets can place rows at their true heights.
 */
export function wrapExtras(m: RowMetrics): Map<number, number> {
  const extra = new Map<number, number>();
  m.lineCounts?.forEach((n, i) => {
    if (n > 1) extra.set(i, (n - 1) * m.lineHeight);
  });
  return extra;
}

const GUTTER_PAD_L = 8;
const MIN_DIGITS = 3;
/** Breathing room after the longest line so the final glyph never hugs the
 * horizontal scroll edge. */
const CODE_PAD_R = 12;
/**
 * Legacy export kept for API compatibility. Long lines are no longer capped:
 * the column widens to the longest rendered row and pans through the native
 * horizontal scroll container.
 */
export const MAX_CODE_COLS = 120;

/**
 * Measure gutters and the content width of the row model. Short lines fit the
 * container (`availWidth` = card body clientWidth); any line wider than the
 * available code column widens `contentWidth` so native horizontal scrolling
 * can pan to its tail. Split mode is fixed: two equal halves of the available
 * width (the odd pixel goes right), never widened by the longest line. Long
 * split cells wrap inside their half instead, so each row grows to its
 * tallest wrapped cell.
 */
export function measureRows(rows: CanvasRow[], availWidth: number): RowMetrics {
  const cw = charWidth();
  let digits = MIN_DIGITS;
  const split = rows.some((r) => r.right !== undefined);
  let maxCols = 0;
  for (const r of rows) {
    const d = String(Math.max(r.oldNo, r.newNo, r.right?.newNo ?? 0)).length;
    if (d > digits) digits = d;
    if (r.kind === "collapsed" || split) continue;
    if (r.text.length > maxCols) maxCols = r.text.length;
  }
  // A wholly new (or wholly deleted) file has only one line-number column.
  const hasOld = split || rows.some((r) => r.oldNo > 0);
  const hasNew = split || rows.some((r) => r.newNo > 0);
  const oldNumRight = hasOld ? GUTTER_PAD_L + digits * cw : GUTTER_PAD_L;
  const newNumRight = !hasNew ? oldNumRight : hasOld ? oldNumRight + (digits + 1) * cw : GUTTER_PAD_L + digits * cw;
  const markerX = newNumRight + cw * 0.5;
  const gutterWidth = markerX + cw * 1.5;
  // The floor keeps the gutter + a sliver of code paintable on absurdly
  // narrow containers; normally this equals the container width exactly.
  const baseWidth = Math.max(Math.ceil(availWidth), Math.ceil(gutterWidth + 40));
  if (split) {
    const leftWidth = Math.floor(baseWidth / 2);
    const rightWidth = baseWidth - leftWidth;
    const colsIn = (width: number) =>
      Math.max(1, Math.floor((width - gutterWidth - CODE_PAD_R) / cw));
    const leftCols = colsIn(leftWidth);
    const rightCols = colsIn(rightWidth);
    const lineCounts = rows.map((r) =>
      Math.max(linesFor(r.text, leftCols), linesFor(r.right?.text ?? "", rightCols)),
    );
    return {
      rows,
      lineHeight: LINE_HEIGHT,
      totalHeight: rows.reduce((sum, _, i) => sum + lineCounts[i] * LINE_HEIGHT, 0),
      gutterWidth,
      oldNumRight,
      newNumRight,
      markerX,
      contentWidth: baseWidth,
      splitMid: leftWidth,
      codeBudget: Math.max(0, leftWidth - gutterWidth),
      lineCounts,
      leftCols,
      rightCols,
    };
  }
  const codeNeed = maxCols > 0 ? Math.ceil(gutterWidth + maxCols * cw + CODE_PAD_R) : 0;
  const contentWidth = Math.max(baseWidth, codeNeed);
  return {
    rows,
    lineHeight: LINE_HEIGHT,
    totalHeight: rows.length * LINE_HEIGHT,
    gutterWidth,
    oldNumRight,
    newNumRight,
    markerX,
    contentWidth,
    splitMid: 0,
    codeBudget: Math.max(0, contentWidth - gutterWidth),
    lineCounts: null,
    leftCols: 0,
    rightCols: 0,
  };
}

/** Flatten parseUnifiedDiff sections into the paint-ready row model. */
export function buildCanvasRows(sections: DiffSection[], mode: "unified" | "split" = "unified"): CanvasRow[] {
  // A new or deleted file has nothing to put beside itself: use the full width.
  const lines = sections.flatMap((s) => (s.type === "collapsed" ? [] : s.rows));
  if (lines.every((l) => l.type === "add") || lines.every((l) => l.type === "del")) mode = "unified";
  const rows: CanvasRow[] = [];
  for (let si = 0; si < sections.length; si++) {
    const section = sections[si];
    if (section.type === "collapsed") {
      rows.push({
        y: rows.length * LINE_HEIGHT,
        kind: "collapsed",
        oldNo: 0,
        newNo: 0,
        text: "",
        count: section.count,
        sectionIndex: si,
      });
      continue;
    }
    if (mode === "unified") {
      for (const row of section.rows) {
        rows.push({
          y: rows.length * LINE_HEIGHT,
          kind: row.type,
          oldNo: row.type === "ctx" || row.type === "del" ? row.oldNo : 0,
          newNo: row.type === "ctx" || row.type === "add" ? row.newNo : 0,
          text: expandTabs(
            row.type === "add" ? row.newCode : row.type === "del" ? row.oldCode : row.oldCode,
          ),
          count: 0,
          sectionIndex: si,
        });
      }
      continue;
    }
    // Split pairing (QALAMIO-51): consecutive dels align index-wise with
    // consecutive adds; the shorter run gets empty filler cells; context
    // rows pair 1:1.
    let dels: DiffRow[] = [];
    let adds: DiffRow[] = [];
    const flush = () => {
      const len = Math.max(dels.length, adds.length);
      for (let i = 0; i < len; i++) {
        const d: DiffRow | undefined = dels[i];
        const a: DiffRow | undefined = adds[i];
        const del = d?.type === "del" ? d : undefined;
        const add = a?.type === "add" ? a : undefined;
        rows.push({
          y: rows.length * LINE_HEIGHT,
          kind: del ? "del" : "add",
          oldNo: del ? del.oldNo : 0,
          newNo: add ? add.newNo : 0,
          text: del ? expandTabs(del.oldCode) : "",
          count: 0,
          sectionIndex: si,
          right: {
            kind: add ? "add" : "empty",
            newNo: add ? add.newNo : 0,
            oldNo: 0,
            text: add ? expandTabs(add.newCode) : "",
          },
        });
      }
      dels = [];
      adds = [];
    };
    for (const row of section.rows) {
      if (row.type === "del") {
        if (adds.length > 0) flush();
        dels.push(row);
      } else if (row.type === "add") {
        adds.push(row);
      } else {
        flush();
        rows.push({
          y: rows.length * LINE_HEIGHT,
          kind: "ctx",
          oldNo: row.oldNo,
          newNo: row.newNo,
          text: expandTabs(row.oldCode),
          count: 0,
          sectionIndex: si,
          right: { kind: "ctx", newNo: row.newNo, oldNo: 0, text: expandTabs(row.newCode) },
        });
      }
    }
    flush();
  }
  return rows;
}
