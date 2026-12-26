// ---------- vertical virtualization for very large files ----------
//
// Browsers cap element heights (~16.7M px in Safari/Firefox, ~33.5M in
// Chromium). A 1M-row diff at 22px needs 22M px of scroll track, which either
// clamps the scrollbar or drops rows. We keep the spacer within
// MAX_SCROLL_HEIGHT and map its scroll travel proportionally onto the virtual
// pixel height of the full row model. Normal files map 1:1 (ratio 1) and pay
// nothing. The canvas still paints the visible rows at their real 22px height;
// only scrolling accelerates through the compressed spacer.

export const MAX_SCROLL_HEIGHT = 15_000_000;

export interface RowOffsets {
  totalHeight: number;
  top(row: number): number;
  window(offset: number, viewportHeight: number, overscan?: number): RowWindow;
}

/** Sparse cumulative overlay heights; memory is proportional to overlays. */
export function createRowOffsets(
  rowCount: number,
  lineHeight: number,
  extraAfterRow: ReadonlyMap<number, number>,
): RowOffsets {
  const rows = [...extraAfterRow]
    .filter(([row, height]) => row >= 0 && row < rowCount && height > 0)
    .sort(([a], [b]) => a - b);
  const indices: number[] = [];
  const prefix: number[] = [];
  let sum = 0;
  for (const [row, height] of rows) {
    indices.push(row);
    sum += height;
    prefix.push(sum);
  }
  const extraBefore = (row: number) => {
    let lo = 0;
    let hi = indices.length;
    while (lo < hi) {
      const mid = (lo + hi) >>> 1;
      if (indices[mid] < row) lo = mid + 1;
      else hi = mid;
    }
    return lo === 0 ? 0 : prefix[lo - 1];
  };
  const top = (row: number) => Math.max(0, Math.min(rowCount, row)) * lineHeight + extraBefore(row);
  const totalHeight = rowCount * lineHeight + sum;
  return {
    totalHeight,
    top,
    window(offset, viewportHeight, overscan = 0) {
      if (rowCount <= 0 || viewportHeight <= 0) return { first: 0, last: -1, offset: 0 };
      const clamped = Math.min(Math.max(0, offset), Math.max(0, totalHeight - viewportHeight));
      let lo = 0;
      let hi = rowCount;
      while (lo < hi) {
        const mid = (lo + hi) >>> 1;
        if (top(mid + 1) <= clamped) lo = mid + 1;
        else hi = mid;
      }
      const first = Math.max(0, lo - overscan);
      let end = lo;
      while (end < rowCount && top(end) < clamped + viewportHeight) end++;
      return { first, last: Math.min(rowCount - 1, end - 1 + overscan), offset: clamped };
    },
  };
}

export interface VerticalMapping {
  totalHeight: number;
  /** Rendered spacer height (<= MAX_SCROLL_HEIGHT). */
  scrollHeight: number;
  /** Visible pane height (the effective scrollport). */
  viewportHeight: number;
  /** Virtual pixels advanced per scroll pixel (1 when uncompressed). */
  ratio: number;
}

export function verticalMapping(
  totalHeight: number,
  viewportHeight: number,
  maxScrollHeight = MAX_SCROLL_HEIGHT,
): VerticalMapping {
  const total = Math.max(0, Number.isFinite(totalHeight) ? totalHeight : 0);
  const vh = Math.max(0, Math.min(total, Number.isFinite(viewportHeight) ? viewportHeight : 0));
  const cap = Math.max(1, maxScrollHeight);
  const scrollHeight = Math.min(total, cap);
  const scrollTravel = Math.max(0, scrollHeight - vh);
  const virtualTravel = Math.max(0, total - vh);
  const ratio = scrollTravel > 0 ? virtualTravel / scrollTravel : 1;
  return { totalHeight: total, scrollHeight, viewportHeight: vh, ratio };
}

/** Convert a spacer scroll offset to a virtual code offset. */
export function virtualOffset(m: VerticalMapping, scrollOffset: number): number {
  const scrollTravel = Math.max(0, m.scrollHeight - m.viewportHeight);
  const clamped = Math.min(Math.max(0, scrollOffset), scrollTravel);
  const maxVirtual = Math.max(0, m.totalHeight - m.viewportHeight);
  return Math.min(maxVirtual, clamped * m.ratio);
}

/** Convert a virtual code offset to its spacer scroll offset. */
export function scrollOffsetForVirtual(m: VerticalMapping, offset: number): number {
  const scrollTravel = Math.max(0, m.scrollHeight - m.viewportHeight);
  const maxVirtual = Math.max(0, m.totalHeight - m.viewportHeight);
  if (scrollTravel <= 0 || maxVirtual <= 0 || m.ratio <= 0) return 0;
  const clamped = Math.min(Math.max(0, offset), maxVirtual);
  return Math.min(scrollTravel, clamped / m.ratio);
}

export interface RowWindow {
  /** First painted row index (including overscan). */
  first: number;
  /** Last painted row index inclusive, or -1 when empty. */
  last: number;
  /** Clamped virtual offset used for row y math. */
  offset: number;
}

/** Row indices intersecting the viewport at a virtual offset. */
export function visibleRowWindow(
  rowCount: number,
  lineHeight: number,
  viewportHeight: number,
  offset: number,
  overscan = 0,
): RowWindow {
  if (!(rowCount > 0) || !(lineHeight > 0) || !(viewportHeight > 0)) {
    return { first: 0, last: -1, offset: 0 };
  }
  const maxOffset = Math.max(0, rowCount * lineHeight - viewportHeight);
  const clamped = Math.min(Math.max(0, offset), maxOffset);
  const first = Math.max(0, Math.floor(clamped / lineHeight) - overscan);
  const last = Math.min(
    rowCount - 1,
    Math.ceil((clamped + viewportHeight) / lineHeight) + overscan,
  );
  return { first, last, offset: clamped };
}
