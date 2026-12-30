// Routes a wireframe arrow as straight segments that never cross an item: from
// under its button, along the empty gap below that row, into the gutter, then
// into the target screen.

export interface Frame {
  left: number;
  right: number;
  height: number;
}

/** Where the triggering item sits: its centre, bottom edge and row bottom. */
export interface Origin {
  x: number;
  bottom: number;
  rowBottom: number;
}

/**
 * The path's points. Without an origin the arrow leaves the frame's side.
 * A target further than the next screen is reached underneath the others.
 * lane keeps arrows that share a gutter apart.
 */
export function arrowPoints(
  from: Frame,
  to: Frame,
  origin: Origin | undefined,
  { enterY, floor, lane, adjacent }: { enterY: number; floor: number; lane: number; adjacent: boolean },
): [number, number][] {
  const exit = from.right + 12 + lane * 8;
  const gapY = origin && origin.rowBottom + 5;
  const start: [number, number][] = origin
    ? [[origin.x, origin.bottom], [origin.x, gapY!], [exit, gapY!]]
    : [[from.right, from.height / 2], [exit, from.height / 2]];
  if (adjacent) return [...start, [exit, enterY], [to.left, enterY]];
  const entry = to.left - 12 - lane * 8;
  const under = floor + 12 + lane * 8;
  return [...start, [exit, under], [entry, under], [entry, enterY], [to.left, enterY]];
}
