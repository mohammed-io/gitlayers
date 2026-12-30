import type { PointerEvent as ReactPointerEvent } from "react";
import {
  memo,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import type { DiffSection, ReviewFinding } from "../../types";
import { scrollBehavior } from "../../lib/scroll";
import {
  FileHighlightProvider,
  useFileHighlight,
} from "../../lib/gpu-highlight";
import { CommentBlock, FindingBlock, type CommentDisplay } from "../../pages/layer/blocks";
import {
  COLORS,
  LINE_HEIGHT,
  MONO_STACK,
  charWidth,
  measureRows,
  invalidateCharWidth,
  rowHeightOf,
  wrapExtras,
  wrapSegments,
  type CanvasRow,
  type RowMetrics,
  type WrapSegment,
} from "./rows";
import { planRowRuns, type CodeRun } from "./spans";
import {
  registerCanvasRows,
  selectionRangeFor,
  clearSelection,
  setSelection,
  useCanvasSelection,
  type Selection,
} from "./selection";
import { resolveAnchors, rowInRanges } from "./anchors";
import {
  scrollOffsetForVirtual,
  verticalMapping,
  virtualOffset,
  createRowOffsets,
} from "./vertical";
import { BIGDIFF_MODE } from "./bigdiff";

// ---------- canvas diff view ----------
//
// One <canvas> per file card paints only the rows intersecting the visible
// window; a spacer div sized rows.length × lineHeight keeps the native
// scrollbar honest. The canvas pane is position:sticky inside the spacer, so
// it pins to the scrolling container with zero main-thread work per scroll
// frame — only the canvas repaint (rAF-aligned) and, when the window slides
// past the overscan, a small overlay re-render.
//
// Horizontal long lines pan through the native horizontal scroll container
// inside the sticky pane: the spacer inside the pane is as wide as the
// longest rendered line, while the canvas stays viewport-sized and pinned
// with position:sticky; left:0. Paint offsets code/gutters by scrollLeft, so
// only the visible glyph columns are filled and long lines keep native
// touch/trackpad/wheel panning. Comment/finding panels live outside the
// horizontal scroller and stay card-width.
//
// Split (side-by-side) mode never widens: the two halves are fixed at half
// the card width each, and long cells wrap word-aware inside their half. A
// wrapped row is N × lineHeight tall (rows.ts lineCounts), so row offsets
// carry the extra height and paint/hit/panel positions read rowHeightOf().
//
// Very large files keep vertical math correct even when rows × lineHeight
// exceeds the browser's maximum element height: vertical.ts compresses the
// spacer to MAX_SCROLL_HEIGHT and maps scroll travel proportionally onto the
// virtual row height. Ordinary files map 1:1.
//
// Rows paint with gpu-lexer token colors: whole-file old/new text is rebuilt
// from the diff sections and parsed while the rows are already on screen in
// plain mono; the colored runs swap in when the parse resolves (regex
// tokenizer fallback when WebGPU is unavailable).
//
// Interactivity lives in a DOM overlay: transparent hit rows (carrying
// data-kbd-file/-line/-kind so the click flows keep working) plus
// comment/finding/composer panels pinned under their anchor rows. Panels are
// plain DOM in spacer coordinates — they scroll natively and never clip.
// Keyboard cursor + shift-selection tint live in the selection store and are
// painted onto the canvas, so they survive rows leaving the painted window.

const OVERSCAN_ROWS = 30;
/** Monospace gutter/label size (12px, like the old row number cells). */
const NUM_FONT = `12px ${MONO_STACK}`;
const CODE_FONT = `13px ${MONO_STACK}`;
/** DOM comment spans render italic; match them for comment token runs. */
const ITALIC_CODE_FONT = `italic ${CODE_FONT}`;
/** Small count badge drawn in the reserved left lane of each gutter. */
const COMMENT_BADGE_LEFT = 3;
const COMMENT_BADGE_FONT = `600 9px ${MONO_STACK}`;

type ScrollHost = HTMLElement | typeof document.documentElement;

/** Locate the container that actually scrolls this element. */
function findScrollHost(el: HTMLElement): ScrollHost {
  let cur = el.parentElement;
  while (cur) {
    const oy = getComputedStyle(cur).overflowY;
    if (oy === "auto" || oy === "scroll") return cur;
    cur = cur.parentElement;
  }
  return document.documentElement;
}

// Registry so cross-card jumps (summaries rail "go to line", keyboard
// navigation) can scroll a canvas diff without depending on overlay rows
// being mounted.
type JumpMode = "center" | "nearest";
/** Least space left above a jumped-to line: a file header and a few lines. */
const SCROLL_OFFSET = 96;
type CanvasJump = (line: number, mode: JumpMode) => void;
const jumps = new Map<string, Set<CanvasJump>>();

export function scrollToCanvasLine(filePath: string, line: number, mode: JumpMode = "center"): boolean {
  const set = jumps.get(filePath);
  if (!set || set.size === 0) return false;
  [...set][set.size - 1](line, mode);
  return true;
}

export interface CanvasDiffViewProps {
  filePath: string;
  /** Parsed diff the rows were built from — feeds the gpu-lexer file
   * versions (old/new text) for syntax highlighting. */
  sections: DiffSection[];
  rows: CanvasRow[];
  /** Comments by the line they render under (already side-resolved). */
  commentsByLine: Map<number, CommentDisplay[]>;
  findingsByLine: Map<number, ReviewFinding[]>;
  /** New-file numbers claimed by an added line; deletions only anchor
   * their blocks when no added line shares the number. */
  addNewNos: Set<number>;
  canComment: boolean;
  onCommentLine?: (kind: "add" | "del", line: number, endLine?: number) => void;
  onResolve?: (id: string) => void;
  /** Single-comment "Send to agent" action, mirroring onResolve. */
  onSend?: (id: string) => void;
  /** Prebuilt composer panel + anchor, pinned under its row (always
   * mounted while open so the draft survives scrolling). */
  composer?: {
    kind: "add" | "del";
    line: number;
    /** Optional last line of a range selection; defaults to line. */
    endLine?: number;
    node: ReactNode;
  } | null;
  /** Row keys (`oldNo:newNo`) belonging to the focused card; other rows
   * paint dimmed so surrounding context recedes. Absent = no dimming. */
  cardRows?: Set<string>;
}

/** Wraps the canvas view in the gpu-lexer provider: both file versions parse
 * while the rows are already painting in plain mono. */
export const CanvasDiffView = memo(function CanvasDiffView(props: CanvasDiffViewProps) {
  return (
    <FileHighlightProvider path={props.filePath} sections={props.sections}>
      <CanvasDiffViewInner {...props} />
    </FileHighlightProvider>
  );
});

const CanvasDiffViewInner = memo(function CanvasDiffViewInner({
  filePath,
  rows,
  commentsByLine,
  findingsByLine,
  addNewNos,
  canComment,
  onCommentLine,
  onResolve,
  onSend,
  composer,
  cardRows,
}: CanvasDiffViewProps) {
  const spacerRef = useRef<HTMLDivElement | null>(null);
  const paneRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const hitWrapRef = useRef<HTMLDivElement | null>(null);
  const blocksRef = useRef<HTMLDivElement | null>(null);
  const hostRef = useRef<ScrollHost | null>(null);
  const [hostH, setHostH] = useState<number>(() =>
    typeof window !== "undefined" ? Math.max(1, window.innerHeight) : 0,
  );
  const [fontTick, setFontTick] = useState(0);
  const [visible, setVisible] = useState<{ first: number; last: number }>({
    first: 0,
    last: 0,
  });
  // Card body width: short lines stay container-fit, long lines widen the
  // horizontal scroll content inside the pane.
  const [containerW, setContainerW] = useState(0);
  const [blockHeights, setBlockHeights] = useState<Map<number, number>>(() => new Map());
  const containerWRef = useRef(0);
  const filePathRef = useRef(filePath);
  filePathRef.current = filePath;
  const cardRowsRef = useRef<Set<string> | undefined>(cardRows);
  cardRowsRef.current = cardRows;

  // Latest-model refs: scroll listeners stay bound while props move.
  const metricsRef = useRef<RowMetrics | null>(null);
  const flashRef = useRef<{ row: number; until: number } | null>(null);
  const visibleRef = useRef(visible);
  const rafRef = useRef(0);
  const firstPaintMarked = useRef(false);
  // Touch/mouse drag guard: horizontal panning (or a vertical swipe) must not
  // open the comment composer when the browser synthesizes a click.
  const tapRef = useRef<{ x: number; y: number; moved: boolean } | null>(null);

  // Highlight + selection state for the painter: both resolve outside the
  // rAF callback (context/store subscriptions) and ride in via refs.
  const hi = useFileHighlight();
  const selection = useCanvasSelection();
  const hiRef = useRef(hi);
  hiRef.current = hi;
  const selRef = useRef<Selection>(selection);
  selRef.current = selection;

  // Token runs per row, computed lazily inside paint() and cached per
  // highlight state — a new state (spans resolved, model refreshed) starts a
  // fresh cache, so pending rows re-plan exactly once per resolution.
  const runsRef = useRef<WeakMap<CanvasRow, CodeRun[] | null> | null>(null);
  const rightRunsRef = useRef<WeakMap<CanvasRow, CodeRun[] | null> | null>(null);
  const runsCache = useMemo(() => new WeakMap<CanvasRow, CodeRun[] | null>(), [hi]);
  const rightRunsCache = useMemo(() => new WeakMap<CanvasRow, CodeRun[] | null>(), [hi]);

  /** Plan (or fetch cached) runs for one row — or its right split cell. */
  const runsFor = (
    row: CanvasRow,
    cell?: { kind: string; oldNo: number; newNo: number; text: string },
  ): CodeRun[] | null => {
    const cache = cell ? rightRunsRef.current : runsRef.current;
    if (!cache) return null;
    let runs = cache.get(row);
    if (runs === undefined) {
      runs = planRowRuns(row, hiRef.current, cell);
      cache.set(row, runs);
    }
    return runs;
  };

  /** Paint one code column. Full text is never truncated; only the glyph
   * columns intersecting the horizontal viewport are filled (native
   * horizontal pan). */
  const paintCode = (
    ctx: CanvasRenderingContext2D,
    row: CanvasRow,
    text: string,
    xContent: number,
    cw: number,
    y: number,
    scrollX: number,
    viewW: number,
    cell?: { kind: string; oldNo: number; newNo: number; text: string },
    /** Split mode: paint only this wrapped line of the text. */
    seg?: WrapSegment,
  ) => {
    if (!text || viewW <= 0) return;
    const startCol = seg
      ? seg.start
      : Math.max(0, Math.floor((scrollX - xContent) / cw) - 1);
    const endCol = seg
      ? Math.min(seg.end, text.length)
      : Math.min(text.length, Math.ceil((scrollX + viewW - xContent) / cw) + 1);
    if (startCol >= text.length || endCol <= startCol) return;
    const baseFont = CODE_FONT;
    const italicFont = ITALIC_CODE_FONT;
    // Columns map to x from the cell origin; a wrapped line starts its first
    // column at the cell's left edge, so shift the origin by its start.
    const xScreen = seg ? xContent - scrollX - seg.start * cw : xContent - scrollX;
    const runs = runsFor(row, cell);
    ctx.textAlign = "left";
    ctx.font = baseFont;
    if (runs && runs.length > 0) {
      let font = baseFont;
      for (const run of runs) {
        if (!run.text) continue;
        const runStart = run.col;
        const runEnd = run.col + run.text.length;
        const start = Math.max(runStart, startCol);
        const end = Math.min(runEnd, endCol, text.length);
        if (start >= end) continue;
        const runText = run.text.slice(start - runStart, end - runStart);
        const want = run.style?.italic ? italicFont : baseFont;
        if (want !== font) {
          ctx.font = want;
          font = want;
        }
        ctx.fillStyle = run.style?.color || COLORS.code;
        ctx.fillText(runText, xScreen + start * cw, y + LINE_HEIGHT / 2 + 0.5);
      }
    } else {
      ctx.font = baseFont;
      ctx.fillStyle = COLORS.code;
      ctx.fillText(text.slice(startCol, endCol), xScreen + startCol * cw, y + LINE_HEIGHT / 2 + 0.5);
    }
  };

  const fallbackWidth =
    typeof window !== "undefined"
      ? Math.max(320, Math.min(window.innerWidth - 48, 1200))
      : 800;
  const metrics = useMemo(
    () => measureRows(rows, containerW || fallbackWidth),
    [rows, fontTick, containerW, fallbackWidth],
  );
  metricsRef.current = metrics;

  /** Re-read the spacer's width; a change re-derives metrics and repaints. */
  const remeasure = useCallback(() => {
    const spacer = spacerRef.current;
    if (!spacer) return;
    const w = spacer.clientWidth;
    if (w > 0 && w !== containerWRef.current) {
      containerWRef.current = w;
      setContainerW(w);
    }
  }, []);

  const host = useCallback((): ScrollHost => {
    if (!hostRef.current) {
      hostRef.current = paneRef.current ? findScrollHost(paneRef.current) : document.documentElement;
    }
    return hostRef.current;
  }, []);

  // Measure before the first browser paint so the first committed frame
  // already carries the real card width and host viewport height (never the
  // full file height as a giant canvas).
  useLayoutEffect(() => {
    remeasure();
    const h = host();
    const ch = h.clientHeight;
    if (ch > 0) setHostH((prev) => (prev === ch ? prev : ch));
  }, [host, remeasure]);

  /** Row index → anchored overlay blocks (comments, findings). */
  const anchors = useMemo(
    () =>
      resolveAnchors(
        rows,
        commentsByLine,
        findingsByLine,
        addNewNos,
        composer
          ? { kind: composer.kind, line: composer.line, endLine: composer.endLine }
          : null,
      ),
    [rows, commentsByLine, findingsByLine, addNewNos, composer],
  );
  const anchorsRef = useRef(anchors);
  anchorsRef.current = anchors;
  const flaggedRef = useRef(findingsByLine);
  flaggedRef.current = findingsByLine;
  // Extra height after a row = its wrapped lines beyond the first, plus any
  // anchored panel measured under it.
  const rowExtras = useMemo(() => {
    const extra = wrapExtras(metrics);
    for (const [row, h] of blockHeights) extra.set(row, (extra.get(row) ?? 0) + h);
    return extra;
  }, [metrics, blockHeights]);
  const rowOffsets = useMemo(
    () => createRowOffsets(rows.length, LINE_HEIGHT, rowExtras),
    [rows.length, rowExtras],
  );
  const rowOffsetsRef = useRef(rowOffsets);
  rowOffsetsRef.current = rowOffsets;

  useLayoutEffect(() => {
    const root = blocksRef.current;
    if (!root) return;
    const measure = () => {
      const next = new Map<number, number>();
      root.querySelectorAll<HTMLElement>("[data-anchor-row]").forEach((el) => {
        const row = Number(el.dataset.anchorRow);
        const height = el.getBoundingClientRect().height;
        if (Number.isInteger(row) && height > 0) next.set(row, height);
      });
      root.querySelectorAll<HTMLElement>("[data-composer-row]").forEach((el) => {
        const row = Number(el.dataset.composerRow);
        const height = el.getBoundingClientRect().height;
        if (Number.isInteger(row) && height > 0) next.set(row, (next.get(row) ?? 0) + height);
      });
      setBlockHeights((prev) => {
        if (prev.size === next.size && [...next].every(([k, v]) => Math.abs((prev.get(k) ?? 0) - v) < 0.5)) return prev;
        return next;
      });
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(root);
    root.querySelectorAll<HTMLElement>("[data-anchor-row]").forEach((el) => observer.observe(el));
    root.querySelectorAll<HTMLElement>("[data-composer-row]").forEach((el) => observer.observe(el));
    return () => observer.disconnect();
  }, [anchors, composer]);

  const paint = useCallback(() => {
    rafRef.current = 0;
    const canvas = canvasRef.current;
    const pane = paneRef.current;
    const spacer = spacerRef.current;
    const m = metricsRef.current;
    if (!canvas || !pane || !spacer || !m || m.rows.length === 0) return;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;

    const dpr = window.devicePixelRatio || 1;
    // Viewport-sized canvas (pinned over the horizontal content); its
    // backing store tracks the canvas's own CSS box × dpr.
    const w = canvas.clientWidth;
    const h = canvas.clientHeight;
    if (w <= 0 || h <= 0) return;
    const bw = Math.round(w * dpr);
    const bh = Math.round(h * dpr);
    if (bw > 0 && bh > 0 && (canvas.width !== bw || canvas.height !== bh)) {
      canvas.width = bw;
      canvas.height = bh;
    }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

    const scrollX = pane.scrollLeft || 0;
    const lineHeight = m.lineHeight;
    // Which rows does the card's intersection with the viewport cover?
    const sRect = spacer.getBoundingClientRect();
    const hRect = host().getBoundingClientRect();
    const offsets = rowOffsetsRef.current;
    const vm = verticalMapping(offsets.totalHeight, h);
    const scrollTravel = Math.max(0, vm.scrollHeight - h);
    const paneOffsetScroll = Math.min(Math.max(hRect.top - sRect.top, 0), scrollTravel);
    const vOffset = virtualOffset(vm, paneOffsetScroll);
    const win = offsets.window(vOffset, h, OVERSCAN_ROWS);
    const first = win.first;
    const last = win.last;
    const offset = win.offset;

    // ---------- paint ----------
    ctx.fillStyle = COLORS.bg;
    ctx.fillRect(0, 0, w, h);
    ctx.textBaseline = "middle";

    const codeX = m.gutterWidth;
    const cw = charWidth();
    const ranges = anchorsRef.current.ranges;
    // Keyboard cursor + shift-selection: painted from the selection store so
    // every row inside the range keeps its tint, painted window or not.
    const selRange = selectionRangeFor(filePathRef.current, m.rows);
    const focus = cardRowsRef.current;
    const rowDimmed = (row: CanvasRow): boolean => {
      if (!focus) return false;
      if (focus.has(`${row.oldNo}:${row.newNo}`)) return false;
      if (row.right) {
        if (focus.has(`${row.oldNo}:0`)) return false;
        const rightNew = row.right.newNo || row.newNo;
        if (rightNew > 0 && focus.has(`0:${rightNew}`)) return false;
      }
      return true;
    };
    const paintCommentBadge = (
      count: number,
      left: number,
      top: number,
      height: number,
    ) => {
      if (count <= 0) return;
      const label = count > 99 ? "99+" : String(count);
      ctx.save();
      ctx.globalAlpha = 1;
      ctx.font = COMMENT_BADGE_FONT;
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      const width = Math.max(12, Math.ceil(ctx.measureText(label).width) + 5);
      const badgeH = 12;
      const bx = left;
      const by = top + (height - badgeH) / 2;
      if (bx + width > 0 && bx < w) {
        ctx.fillStyle = COLORS.commentBadge;
        ctx.beginPath();
        if (typeof ctx.roundRect === "function") {
          ctx.roundRect(bx, by, width, badgeH, Math.min(6, width / 2));
        } else {
          ctx.rect(bx, by, width, badgeH);
        }
        ctx.fill();
        ctx.fillStyle = COLORS.commentBadgeText;
        ctx.fillText(label, bx + width / 2, by + badgeH / 2 + 0.5);
      }
      ctx.restore();
    };
    for (let i = first; i <= last; i++) {
      const row = m.rows[i];
      const y = offsets.top(i) - offset;
      if (row.kind === "collapsed") {
        ctx.fillStyle = COLORS.collapsedBg;
        ctx.fillRect(0, y, w, lineHeight);
        ctx.fillStyle = COLORS.collapsedBorder;
        ctx.fillRect(0, y, w, 1);
        ctx.fillRect(0, y + lineHeight - 1, w, 1);
        ctx.font = NUM_FONT;
        ctx.textAlign = "left";
        ctx.fillStyle = COLORS.collapsedFaint;
        ctx.fillText("›", 12, y + lineHeight / 2 + 0.5);
        ctx.fillStyle = COLORS.collapsedText;
        ctx.fillText(`${row.count} unmodified lines`, 32, y + lineHeight / 2 + 0.5);
        continue;
      }
      const badgeCount = anchorsRef.current.byRow.get(i)?.comments.length ?? 0;
      const dimmed = rowDimmed(row);
      const baseAlpha = ctx.globalAlpha;
      if (dimmed) ctx.globalAlpha = 0.45;
      if (m.splitMid > 0 && row.right) {
        // Side-by-side: old column left of the divider, new column right
        // of it. Each half is fixed-width; long cells wrap inside it, so the
        // row paints `rowH` tall with gutters on its first visual line.
        const rowH = rowHeightOf(m, i);
        const rightGutterX = m.splitMid;
        const rightCodeX = rightGutterX + m.gutterWidth;
        const splitScreenX = m.splitMid - scrollX;
        const leftEnd = Math.min(w, Math.max(0, splitScreenX));
        const rightStart = leftEnd;
        // column backgrounds + bars
        if (row.kind === "del") {
          if (leftEnd > 0) {
            ctx.fillStyle = COLORS.delBg;
            ctx.fillRect(0, y, leftEnd, rowH);
          }
          const barX = -scrollX;
          if (barX + 2 > 0 && barX < w) {
            ctx.fillStyle = COLORS.delBar;
            ctx.fillRect(barX, y, 2, rowH);
          }
        }
        if (row.right.kind === "add") {
          if (rightStart < w) {
            ctx.fillStyle = COLORS.addBg;
            ctx.fillRect(rightStart, y, w - rightStart, rowH);
          }
          if (splitScreenX >= 0 && splitScreenX < w) {
            ctx.fillStyle = COLORS.addBar;
            ctx.fillRect(splitScreenX, y, 2, rowH);
          }
        }
        if (row.right.kind !== "del" && row.newNo > 0 && flaggedRef.current.has(row.newNo)) {
          ctx.fillStyle = "rgba(239, 189, 107, 0.18)";
          ctx.fillRect(rightStart, y, w - rightStart, rowH);
          ctx.fillStyle = "#efbd6b";
          ctx.fillRect(rightStart, y, 3, rowH);
        }
        // selection tints (full row, both columns)
        if (ranges.length > 0 && rowInRanges(row, ranges)) {
          ctx.fillStyle = COLORS.threadTint;
          ctx.fillRect(0, y, w, rowH);
        }
        if (i === selRange.cursor) {
          ctx.fillStyle = COLORS.cursorTint;
          ctx.fillRect(0, y, w, rowH);
        } else if (i >= selRange.lo && i <= selRange.hi) {
          ctx.fillStyle = COLORS.rangeTint;
          ctx.fillRect(0, y, w, rowH);
        }
        // divider
        if (splitScreenX >= 0 && splitScreenX < w) {
          ctx.fillStyle = COLORS.collapsedBorder;
          ctx.fillRect(splitScreenX, y, 1, rowH);
        }
        // left gutter (old no) + marker
        ctx.font = NUM_FONT;
        ctx.textAlign = "right";
        ctx.fillStyle = COLORS.gutter;
        const leftNoX = m.oldNumRight - scrollX;
        if (row.oldNo > 0 && leftNoX > -40 && leftNoX < w + 40) {
          ctx.fillText(String(row.oldNo), leftNoX, y + lineHeight / 2 + 0.5);
        }
        if (row.kind === "del") {
          ctx.textAlign = "left";
          ctx.fillStyle = COLORS.delMarker;
          const markerX = m.markerX - scrollX;
          if (markerX > -20 && markerX < w + 20) {
            ctx.fillText("−", markerX, y + lineHeight / 2 + 0.5);
          }
        }
        // right gutter (new no) + marker
        ctx.font = NUM_FONT;
        ctx.textAlign = "right";
        ctx.fillStyle = COLORS.gutter;
        const rightNoX = rightGutterX + m.newNumRight - scrollX;
        if (row.right.newNo > 0 && rightNoX > -40 && rightNoX < w + 40) {
          ctx.fillText(String(row.right.newNo), rightNoX, y + lineHeight / 2 + 0.5);
        }
        if (row.right.kind === "add") {
          ctx.textAlign = "left";
          ctx.fillStyle = COLORS.addMarker;
          const markerX = rightGutterX + m.markerX - scrollX;
          if (markerX > -20 && markerX < w + 20) {
            ctx.fillText("+", markerX, y + lineHeight / 2 + 0.5);
          }
        }
        // left / right code: one wrapped segment per visual line
        const rightText = row.right.kind !== "empty" ? row.right.text : "";
        const cell = rightText
          ? { kind: row.right.kind, oldNo: row.oldNo, newNo: row.right.newNo, text: rightText }
          : undefined;
        const leftSegs = wrapSegments(row.text, m.leftCols);
        const rightSegs = wrapSegments(rightText, m.rightCols);
        for (let k = 0; k < rowH / m.lineHeight; k++) {
          const lineY = y + k * m.lineHeight;
          if (leftSegs[k]) paintCode(ctx, row, row.text, codeX, cw, lineY, scrollX, w, undefined, leftSegs[k]);
          if (cell && rightSegs[k]) paintCode(ctx, row, rightText, rightCodeX, cw, lineY, scrollX, w, cell, rightSegs[k]);
        }
        if (badgeCount > 0) {
          const badgeX =
            row.right.kind !== "empty"
              ? rightGutterX + COMMENT_BADGE_LEFT - scrollX
              : COMMENT_BADGE_LEFT - scrollX;
          paintCommentBadge(badgeCount, badgeX, y, lineHeight);
        }
        ctx.globalAlpha = baseAlpha;
        continue;
      }
      // Tints cover every visual line of a wrapped row.
      const rowH = rowHeightOf(m, i);
      if (row.kind !== "ctx") {
        const add = row.kind === "add";
        ctx.fillStyle = add ? COLORS.addBg : COLORS.delBg;
        ctx.fillRect(0, y, w, rowH);
        ctx.fillStyle = add ? COLORS.addBar : COLORS.delBar;
        ctx.fillRect(0, y, 2, rowH);
      }
      // selection tints (under the text, like the old row classes)
      if (row.newNo > 0 && flaggedRef.current.has(row.newNo)) {
        ctx.fillStyle = "rgba(239, 189, 107, 0.18)";
        ctx.fillRect(0, y, w, rowH);
        ctx.fillStyle = "#efbd6b";
        ctx.fillRect(0, y, 3, rowH);
      }
      if (ranges.length > 0 && rowInRanges(row, ranges)) {
        ctx.fillStyle = COLORS.threadTint;
        ctx.fillRect(0, y, w, rowH);
      }
      if (i === selRange.cursor) {
        ctx.fillStyle = COLORS.cursorTint;
        ctx.fillRect(0, y, w, rowH);
        ctx.fillStyle = COLORS.cursorBar;
        ctx.fillRect(0, y, 2, rowH);
      } else if (i >= selRange.lo && i <= selRange.hi) {
        ctx.fillStyle = COLORS.rangeTint;
        ctx.fillRect(0, y, w, rowH);
      }
      // gutter: old no, new no, +/-/space marker
      ctx.font = NUM_FONT;
      ctx.textAlign = "right";
      ctx.fillStyle = COLORS.gutter;
      const oldNoX = m.oldNumRight - scrollX;
      const newNoX = m.newNumRight - scrollX;
      if (row.oldNo > 0 && oldNoX > -40 && oldNoX < w + 40) {
        ctx.fillText(String(row.oldNo), oldNoX, y + lineHeight / 2 + 0.5);
      }
      if (row.newNo > 0 && newNoX > -40 && newNoX < w + 40) {
        ctx.fillText(String(row.newNo), newNoX, y + lineHeight / 2 + 0.5);
      }
      if (row.kind !== "ctx") {
        ctx.textAlign = "left";
        ctx.fillStyle = row.kind === "add" ? COLORS.addMarker : COLORS.delMarker;
        const markerX = m.markerX - scrollX;
        if (markerX > -20 && markerX < w + 20) {
          ctx.fillText(row.kind === "add" ? "+" : "−", markerX, y + lineHeight / 2 + 0.5);
        }
      }
      // code: token runs when highlighting is available, plain mono while
      // the gpu parse is in flight. One wrapped segment per visual line.
      if (row.text) {
        wrapSegments(row.text, m.leftCols).forEach((seg, k) =>
          paintCode(ctx, row, row.text, codeX, cw, y + k * m.lineHeight, scrollX, w, undefined, seg),
        );
      }
      if (badgeCount > 0) {
        paintCommentBadge(badgeCount, COMMENT_BADGE_LEFT - scrollX, y, lineHeight);
      }
      ctx.globalAlpha = baseAlpha;
    }

    // keyboard-jump flash (summaries rail → line)
    const flash = flashRef.current;
    if (flash && flash.row >= first && flash.row <= last) {
      const y = offsets.top(flash.row) - offset;
      const flashH = rowHeightOf(m, flash.row);
      ctx.fillStyle = COLORS.cursorTint;
      ctx.fillRect(0, y, w, flashH);
      ctx.fillStyle = COLORS.cursorBar;
      ctx.fillRect(0, y, 2, flashH);
    }

    // Hit rows ride the same offset the canvas just painted — written
    // imperatively so scrolling never re-renders React.
    const wrap = hitWrapRef.current;
    if (wrap) {
      wrap.style.transform = `translateY(${offsets.top(first) - offset}px)`;
    }
    // Anchored DOM panels: 1:1 files have zero delta; compressed huge files
    // remap the virtual row offset into spacer coordinates.
    const blocks = blocksRef.current;
    if (blocks) {
      blocks.style.transform = `translateY(${paneOffsetScroll - offset}px)`;
    }

    if (BIGDIFF_MODE) {
      // Perf harness: paint counter + first-paint measure (bigdiff mode).
      const dev = window as unknown as { __canvasPaints?: number };
      dev.__canvasPaints = (dev.__canvasPaints ?? 0) + 1;
      if (!firstPaintMarked.current) {
        firstPaintMarked.current = true;
        try {
          performance.mark("canvas:first-paint");
          if (performance.getEntriesByName("bigdiff:generated").length > 0) {
            performance.measure(
              "canvas:gen-to-first-paint",
              "bigdiff:generated",
              "canvas:first-paint",
            );
          }
        } catch {
          // marks unavailable — instrumentation only, never fatal
        }
      }
    }

    // Overlay window: only re-render when the painted window moved.
    const prev = visibleRef.current;
    if (prev.first !== first || prev.last !== last) {
      visibleRef.current = { first, last };
      setVisible({ first, last });
    }
  }, []);

  const schedulePaint = useCallback(() => {
    if (rafRef.current) return;
    rafRef.current = requestAnimationFrame(paint);
  }, [paint]);

  // Fresh token runs (spans resolved or failed) → repaint with the new plan.
  useEffect(() => {
    runsRef.current = runsCache;
    rightRunsRef.current = rightRunsCache;
    schedulePaint();
  }, [runsCache, rightRunsCache, schedulePaint]);

  // Selection changed elsewhere (keyboard nav, Esc) → repaint the tints.
  useEffect(() => {
    schedulePaint();
  }, [selection, schedulePaint]);

  // Comment anchors feed the gutter count badges; focused card rows feed
  // the dimming state. Repaint when either prop moves.
  useEffect(() => {
    schedulePaint();
  }, [anchors, schedulePaint]);
  useEffect(() => {
    schedulePaint();
  }, [cardRows, schedulePaint]);

  const jumpToLine = useCallback(
    (line: number, mode: JumpMode = "center") => {
      const m = metricsRef.current;
      const spacer = spacerRef.current;
      if (!m || !spacer || m.rows.length === 0) return;
      // First row whose anchor line matches (added → new no, deleted → old;
      // split rows match either column).
      let row = -1;
      for (let i = 0; i < m.rows.length; i++) {
        const r = m.rows[i];
        if (
          (r.kind === "add" && r.newNo === line) ||
          (r.kind === "del" && r.oldNo === line) ||
          (r.kind === "ctx" && (r.newNo === line || r.oldNo === line)) ||
          (r.right != null &&
            ((r.right.kind === "add" && r.right.newNo === line) ||
              (r.right.kind === "ctx" && r.right.newNo === line) ||
              (r.kind === "del" && r.oldNo === line)))
        ) {
          row = i;
          break;
        }
      }
      if (row < 0) return;
      const h = host();
      const sRect = spacer.getBoundingClientRect();
      const hRect = h.getBoundingClientRect();
      const hostH = Math.max(1, h.clientHeight);
      const paneH = Math.min(m.totalHeight, hostH);
      const vm = verticalMapping(m.totalHeight, paneH);
      const currentCardScroll = Math.min(
        Math.max(hRect.top - sRect.top, 0),
        Math.max(0, vm.scrollHeight - paneH),
      );
      const currentVirtual = virtualOffset(vm, currentCardScroll);
      const rowTop = rowOffsetsRef.current.top(row);
      const rowBottom = rowTop + rowHeightOf(m, row);
      const viewportH = vm.viewportHeight;
      // Unified top delta formula: scrolling host by delta changes the
      // card-relative scroll offset by delta. Compute target virtual offset
      // (nearest scrolls only if the row is off-screen; center centers it).
      let targetVirtual = currentVirtual;
      if (mode === "nearest") {
        if (rowTop < currentVirtual) targetVirtual = rowTop;
        else if (rowBottom > currentVirtual + viewportH) targetVirtual = rowBottom - viewportH;
        else targetVirtual = currentVirtual;
      } else {
        targetVirtual = rowTop + rowHeightOf(m, row) / 2 - viewportH / 2;
      }
      const targetScroll = scrollOffsetForVirtual(vm, targetVirtual);
      // Scroll offset: a centred line still keeps room above it, clear of the
      // sticky toolbar, when it sits too near the top of its file to centre.
      const room = (h.querySelector<HTMLElement>("[data-lr-toolbar]")?.offsetHeight ?? 0) + SCROLL_OFFSET;
      const above = rowTop - virtualOffset(vm, targetScroll);
      const short = mode === "center" ? Math.max(0, room - above) : 0;
      h.scrollTo({ top: h.scrollTop + sRect.top - hRect.top + targetScroll - short, behavior: scrollBehavior() });
      flashRef.current = { row, until: Date.now() + 1500 };
      schedulePaint();
      window.setTimeout(() => {
        flashRef.current = null;
        schedulePaint();
      }, 1500);
    },
    [schedulePaint],
  );

  // Publish the row model to the keyboard-navigation registry (selection
  // store) for as long as this card is mounted.
  useEffect(() => registerCanvasRows(filePath, rows), [filePath, rows]);

  // Model swaps (live diff refresh) resize the canvas without a pane resize.
  useEffect(() => {
    schedulePaint();
  }, [metrics, rowOffsets, hostH, schedulePaint]);

  // Wire listeners once; refs keep the handlers current.
  useEffect(() => {
    const pane = paneRef.current;
    const spacer = spacerRef.current;
    if (!pane || !spacer) return;
    const h = host();
    hostRef.current = h;
    h.addEventListener("scroll", schedulePaint, { passive: true });
    pane.addEventListener("scroll", schedulePaint, { passive: true });
    const ro = new ResizeObserver(() => {
      const ch = h.clientHeight;
      setHostH((prev) => (prev === ch ? prev : ch));
      remeasure();
      schedulePaint();
    });
    // The spacer carries the card body width; pane/host track mount and
    // height changes.
    ro.observe(spacer);
    ro.observe(pane);
    ro.observe(h);
    const onResize = () => {
      remeasure();
      schedulePaint();
    };
    window.addEventListener("resize", onResize);
    // Remeasure when web fonts finish loading (metrics may predate the font).
    let cancelled = false;
    document.fonts?.ready.then(() => {
      if (!cancelled) {
        invalidateCharWidth();
        setFontTick((t) => t + 1);
      }
    });
    schedulePaint();
    return () => {
      cancelled = true;
      h.removeEventListener("scroll", schedulePaint);
      pane.removeEventListener("scroll", schedulePaint);
      ro.disconnect();
      window.removeEventListener("resize", onResize);
      if (rafRef.current) cancelAnimationFrame(rafRef.current);
      rafRef.current = 0;
    };
  }, [schedulePaint, remeasure, host]);

  // Cross-card jump registry.
  useEffect(() => {
    let set = jumps.get(filePath);
    if (!set) {
      set = new Set();
      jumps.set(filePath, set);
    }
    set.add(jumpToLine);
    return () => {
      set!.delete(jumpToLine);
      if (set!.size === 0) jumps.delete(filePath);
    };
  }, [filePath, jumpToLine]);

  if (rows.length === 0) return null;

  const effectiveHostH =
    hostH > 0 ? hostH : typeof window !== "undefined" ? Math.max(1, window.innerHeight) : 1;
  const vm = verticalMapping(rowOffsets.totalHeight, Math.min(rowOffsets.totalHeight, effectiveHostH));
  const paneH = Math.min(rowOffsets.totalHeight, effectiveHostH || rowOffsets.totalHeight);
  const canvasW = containerW > 0 ? containerW : fallbackWidth;
  const { first, last } = visible;

  const tapAllowed = () => !tapRef.current?.moved;
  // Mouse drag across rows selects a range on one side of the diff.
  const drag = useRef<{ kind: "add" | "del"; from: number; to: number } | null>(null);
  const dragged = useRef(false);
  const startDrag = (kind: "add" | "del", line: number) => (e: ReactPointerEvent) => {
    if (e.pointerType !== "mouse" || e.button !== 0 || !onCommentLine) return;
    e.preventDefault();
    drag.current = { kind, from: line, to: line };
    dragged.current = false;
    window.addEventListener(
      "pointerup",
      () => {
        const d = drag.current;
        drag.current = null;
        if (!d || d.from === d.to) return;
        dragged.current = true;
        clearSelection();
        onCommentLine(d.kind, Math.min(d.from, d.to), Math.max(d.from, d.to));
        // The click that follows this pointerup belongs to the drag.
        window.setTimeout(() => (dragged.current = false), 0);
      },
      { once: true },
    );
  };
  const extendDrag = (row: CanvasRow) => () => {
    const d = drag.current;
    if (!d) return;
    const line = d.kind === "del" ? (row.kind === "del" ? row.oldNo : 0) : row.right?.newNo || row.newNo;
    if (!line) return;
    d.to = line;
    const at = (n: number) => ({ file: filePath, kind: d.kind === "del" ? ("del" as const) : row.kind === "ctx" && n === line ? ("ctx" as const) : ("add" as const), line: n });
    setSelection(at(line), { file: filePath, kind: d.kind, line: d.from });
  };
  const comment = (kind: "add" | "del", line: number) => {
    if (!onCommentLine || dragged.current || !tapAllowed()) return;
    onCommentLine(kind, line);
  };

  // Hit rows for the visible window (+ data-kbd-* for keyboard flows).
  const hitRows: ReactNode[] = [];
  const split = metrics.splitMid > 0;
  for (let i = first; i <= last && i < rows.length; i++) {
    const row = rows[i];
    if (row.kind === "collapsed") continue;
    if (split && row.right) {
      // Split mode: two click zones — old side comments on the deleted
      // line, new side on the added line (anchors stay new-side overall).
      const leftClickable = canComment && onCommentLine && row.kind === "del";
      const rightClickable =
        canComment && onCommentLine && (row.right.kind === "add" || row.right.kind === "ctx");
      hitRows.push(
        <div key={i} className="absolute left-0 right-0" style={{ top: rowOffsets.top(i) - rowOffsets.top(first), height: rowHeightOf(metrics, i) }}>
          <div
            data-kbd-file={filePath}
            data-kbd-kind={row.kind}
            data-kbd-line={row.oldNo}
            data-commentable={leftClickable || undefined}
            className="absolute top-0 bottom-0 left-0 touch-manipulation"
            style={{ width: metrics.splitMid, cursor: leftClickable ? "pointer" : undefined }}
            onClick={leftClickable ? () => comment("del", row.oldNo) : undefined}
          />
          <div
            data-commentable={rightClickable || undefined}
            className="absolute top-0 bottom-0 right-0 touch-manipulation"
            style={{
              left: metrics.splitMid,
              width: metrics.contentWidth - metrics.splitMid,
              cursor: rightClickable ? "pointer" : undefined,
            }}
            onPointerDown={rightClickable && row.right!.newNo > 0 ? startDrag("add", row.right!.newNo) : undefined}
            onPointerEnter={extendDrag(row)}
            onClick={
              rightClickable && row.right.kind !== "empty" && row.right.newNo > 0
                ? () => comment("add", row.right!.newNo)
                : undefined
            }
          />
        </div>,
      );
      continue;
    }
    const clickable = canComment && onCommentLine && row.kind !== "ctx";
    hitRows.push(
      <div
        key={i}
        data-kbd-file={filePath}
        data-kbd-kind={row.kind}
        data-kbd-line={row.kind === "del" ? row.oldNo : row.newNo}
        data-commentable={clickable || undefined}
        className="absolute left-0 right-0 touch-manipulation select-none"
        onPointerDown={clickable ? startDrag(row.kind as "add" | "del", row.kind === "add" ? row.newNo : row.oldNo) : undefined}
        onPointerEnter={extendDrag(row)}
        style={{ top: rowOffsets.top(i) - rowOffsets.top(first), height: rowHeightOf(metrics, i), cursor: clickable ? "pointer" : undefined }}
        onClick={
          clickable
            ? () =>
                comment(
                  row.kind as "add" | "del",
                  row.kind === "add" ? row.newNo : row.oldNo,
                )
            : undefined
        }
      >
        {/* hit rows carry data-kbd-* for click flows; tints paint on the
            canvas from the selection store */}
      </div>,
    );
  }

  // Anchored blocks are sparse (comments/findings only), so keep them mounted
  // for stable measured heights while code rows remain virtualized.
  const blocks: ReactNode[] = [];
  for (const [rowIdx, b] of anchors.byRow) {
    blocks.push(
      <div key={rowIdx} data-anchor-row={rowIdx} className="absolute inset-x-0 z-10" style={{ top: rowOffsets.top(rowIdx) + rowHeightOf(metrics, rowIdx) }}>
        {b.comments.map((c) => (
          <CommentBlock key={c.id} comment={c} onResolve={onResolve} onSend={onSend} />
        ))}
        {b.findings.map((f) => (
          <FindingBlock key={f.id} finding={f} />
        ))}
      </div>,
    );
  }

  return (
    <div ref={spacerRef} className="relative" style={{ height: vm.scrollHeight }}>
      <div
        ref={paneRef}
        className="sticky top-0 w-full overflow-x-auto overflow-y-hidden"
        style={{
          height: paneH,
          overscrollBehaviorX: "contain",
          touchAction: "pan-x pan-y pinch-zoom",
        }}
        onPointerDown={(e) => {
          tapRef.current = { x: e.clientX, y: e.clientY, moved: false };
        }}
        onPointerMove={(e) => {
          const t = tapRef.current;
          if (!t || t.moved) return;
          if (Math.abs(e.clientX - t.x) + Math.abs(e.clientY - t.y) > 8) t.moved = true;
        }}
        onPointerCancel={() => {
          if (tapRef.current) tapRef.current.moved = true;
        }}
      >
        <div
          className="relative"
          style={{ width: metrics.contentWidth, height: "100%" }}
        >
          <canvas
            ref={canvasRef}
            className="sticky left-0 top-0 block select-none"
            style={{ width: canvasW, height: "100%", pointerEvents: "none" }}
          />
          {/* Hit layer: transparent rows over the painted window. paint() owns
              the wrapper transform imperatively — React must not — so clicks
              stay glued to the canvas rows without re-rendering on every
              scroll frame. The layer sits in horizontal content coordinates
              and pans natively with the code. */}
          {hitRows.length > 0 && (
            <div
              ref={hitWrapRef}
              className="absolute left-0 top-0"
              style={{
                width: metrics.contentWidth,
                 height: rowOffsets.top(last + 1) - rowOffsets.top(first),
              }}
            >
              {hitRows}
            </div>
          )}
        </div>
      </div>
      {/* anchored comment/finding/composer panels — DOM, native scroll */}
      <div ref={blocksRef} className="absolute inset-x-0 top-0 z-10">
        {blocks}
        {anchors.composerRow >= 0 && composer ? (
          <div data-composer-row={anchors.composerRow} className="absolute inset-x-0 z-10" style={{ top: rowOffsets.top(anchors.composerRow) + rowHeightOf(metrics, anchors.composerRow) + (anchors.byRow.has(anchors.composerRow) ? blockHeights.get(anchors.composerRow) ?? 0 : 0) }}>
            {composer.node}
          </div>
        ) : null}
      </div>
    </div>
  );
});
