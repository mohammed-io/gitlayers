// A low-fi wireframe of what a layer changes for the person using it. The
// diagrams step says what is on each screen; this draws it, with the changed
// parts highlighted and each arrow leaving the control that triggers it.
import type { ScreenItem as Item, Screens } from "../../types";
import { arrowPoints, type Origin } from "../../lib/screen-arrows";

const WIDTH = 300;
const GAP = 140;
const HEIGHTS: Record<Item["kind"], number> = { button: 28, round: 56, input: 44, text: 20, heading: 24, block: 96, progress: 6 };
// A wireframe is ink on paper, whatever the app's theme: one colour marks what
// is new, red marks words the code does not have.
const PAPER = "#f4f3ef";
const FILL = "#e4e2dc";
const INK = "#2b2b30";
const DIM = "#6b6a70";
const EDGE = "#8d8b85";
const NEW = "#1d5fd1";
const NEW_FILL = "#dbe7fb";
const BAD = "#b3261e";
const ARROW = "#8ab4f8";
const BAR = 26;

const clip = (text: string, width: number) => {
  const max = Math.max(2, Math.floor(width / 6.4));
  return text.length > max ? `${text.slice(0, max - 1)}…` : text;
};

/** Words grouped into lines short enough to sit between two screens. */
const lines = (text: string, max = 19) =>
  text.split(/\s+/).reduce<string[]>((out, word) => {
    const last = out[out.length - 1];
    return last && `${last} ${word}`.length <= max ? [...out.slice(0, -1), `${last} ${word}`] : [...out, word];
  }, []);

// Words take the room they need; the content areas share what is left.
const wanted = (item: Item) =>
  item.kind === "block" || item.kind === "input" || item.kind === "progress"
    ? WIDTH
    : item.kind === "round"
      ? Math.max(40, item.label.length * 6.6 + 8)
      : item.label.length * 6.6 + 22;

function Shape({ item, x, y, width }: { item: Item; x: number; y: number; width: number }) {
  const height = HEIGHTS[item.kind];
  const edge = item.unverified ? BAD : item.new ? NEW : EDGE;
  const fill = item.new ? NEW_FILL : item.kind === "button" || item.kind === "round" ? FILL : item.kind === "input" ? "#fff" : "none";
  const where = item.unverified ? "Not found in the code" : item.file ? `${item.file}:${item.line}` : "Example value";
  const centred = item.kind === "button" || item.kind === "round" || item.kind === "block";
  const boxed = item.kind === "button" || item.kind === "input" || item.kind === "block" || ((item.new || item.unverified) && item.kind !== "round");
  const label = clip(item.label, width);
  // A block's description wraps inside it, so it is read in full.
  const words = item.kind === "block" ? lines(item.label, Math.floor((width - 32) / 6.2)).slice(0, 4) : [];
  const tag = Math.min(width - 16, Math.max(0, ...words.map((w) => w.length)) * 6.2 + 20);
  const tagHeight = words.length * 14 + 8;
  return (
    <g>
      <title>{`${item.label}\n${item.new ? "Changed here. " : ""}${where}`}</title>
      {item.kind === "progress" && <rect x={x} y={y} width={width} height={6} rx={3} fill={FILL} stroke={EDGE} />}
      {item.kind === "progress" && <rect x={x} y={y} width={width / 3} height={6} rx={3} fill={item.new ? NEW : EDGE} />}
      {item.kind === "round" && <circle cx={x + width / 2} cy={y + 20} r={19} fill={fill} stroke={edge} strokeWidth={1.5} />}
      {item.kind !== "progress" && item.kind !== "round" && boxed && (
        <rect x={x} y={y} width={width} height={height} rx={3} fill={fill} stroke={edge} strokeWidth={1.5} strokeDasharray={item.unverified ? "4 3" : undefined} />
      )}
      {/* Content stands in as grey lines of text, with its name on top. */}
      {item.kind === "block" &&
        [0.7, 0.9, 0.55, 0.8, 0.65, 0.85].map((share, i) => (
          <rect key={i} x={x + 10} y={y + 12 + i * 13} width={(width - 20) * share} height={5} rx={2} fill={item.new ? "#b6c9ee" : "#d3d1ca"} />
        ))}
      {item.kind === "block" && <rect x={x + (width - tag) / 2} y={y + (height - tagHeight) / 2} width={tag} height={tagHeight} rx={3} fill={PAPER} stroke={edge} />}
      {words.map((word, i) => (
        <text key={i} x={x + width / 2} y={y + (height - tagHeight) / 2 + 15 + i * 14} textAnchor="middle" fontSize={11} fill={INK}>
          {word}
        </text>
      ))}
      {item.kind === "input" && <line x1={x + 7} y1={y + 14} x2={x + 7} y2={y + height - 14} stroke={INK} />}
      {item.kind !== "progress" && item.kind !== "block" && (
        <text
          x={centred ? x + width / 2 : x + (item.kind === "input" ? 13 : 6)}
          y={y + (item.kind === "round" ? 52 : height / 2 + 4)}
          textAnchor={centred ? "middle" : "start"}
          fontSize={item.kind === "heading" ? 14 : 11}
          fontWeight={item.kind === "heading" || item.new ? 600 : 400}
          fill={item.unverified ? BAD : item.kind === "input" || item.placeholder ? DIM : INK}
        >
          {label}
        </text>
      )}
    </g>
  );
}

/** A long item may be shortened to this to keep its row together. */
const SHRUNK = 60;

/** A row that still does not fit continues on the next line. */
const wrap = (row: Item[]) =>
  row.reduce<Item[][]>((out, item) => {
    const last = out[out.length - 1];
    const fits = last && [...last, item].reduce((sum, i) => sum + Math.min(wanted(i), SHRUNK) + 6, -6) <= WIDTH - 24;
    return fits ? [...out.slice(0, -1), [...last, item]] : [...out, [item]];
  }, []);

/** Rows stack; items in a row split it, short ones keeping their own width. */
function layout(rows: Item[][]) {
  let y = BAR + 12;
  const origins = new Map<string, Origin>();
  const shapes = rows.flatMap(wrap).flatMap((row, r) => {
    const rowBottom = y + Math.max(...row.map((item) => HEIGHTS[item.kind]), 0);
    const room = WIDTH - 24 - 6 * (row.length - 1);
    const total = row.reduce((sum, item) => sum + wanted(item), 0);
    const spare = total < room ? (room - total) / row.length : 0;
    const widest = Math.max(...row.map(wanted));
    let x = 12;
    const drawn = row.map((item, i) => {
      // Only the longest item gives up space, so short labels stay readable.
      const excess = wanted(item) === widest ? Math.max(0, total - room) : 0;
      const width = wanted(item) - excess + (item.kind === "round" ? 0 : spare);
      const gap = item.kind === "round" ? spare : 0;
      const shape = <Shape key={`${r}.${i}`} item={item} x={x + gap / 2} y={y} width={width} />;
      origins.set(item.label.toLowerCase(), { x: x + gap / 2 + width / 2, bottom: y + HEIGHTS[item.kind] + (item.kind === "round" ? 4 : 0), rowBottom });
      x += width + gap + 6;
      return shape;
    });
    y = rowBottom + 10;
    return drawn;
  });
  return { shapes, origins, height: y + 4 };
}

export function LayerScreens({ drawing }: { drawing: Screens }) {
  const screens = (drawing.screens ?? []).map((screen, index) => {
    // Highlighting everything highlights nothing, so such a screen is drawn plain.
    const rows = screen.rows ?? [];
    const allNew = rows.flat().every((item) => item.new);
    const left = index * (WIDTH + GAP);
    return {
      ...screen,
      ...layout(allNew ? rows.map((row) => row.map((item) => ({ ...item, new: false }))) : rows),
      left,
      right: left + WIDTH,
    };
  });
  const tallest = Math.max(0, ...screens.map((s) => s.height));
  const arrows = (drawing.arrows ?? []).map((move, i, all) => {
    const from = screens[move.from];
    const to = screens[move.to];
    const origin = from.origins.get((move.on ?? "").toLowerCase());
    const enterY = BAR + 30 + all.slice(0, i).filter((a) => a.to === move.to).length * 44;
    const points = arrowPoints(from, to, origin && { ...origin, x: from.left + origin.x }, {
      enterY,
      floor: tallest,
      lane: all.slice(0, i).filter((a) => a.from === move.from).length,
      adjacent: move.to === move.from + 1,
    });
    return { ...move, points, enterY, x: to.left - GAP / 2 };
  });
  const width = Math.max(WIDTH, screens.length * (WIDTH + GAP) - GAP);
  const height = Math.max(tallest, ...arrows.flatMap((a) => a.points.map(([, y]) => y + 8)));

  return (
    <div className="mx-3 mb-4 overflow-x-auto rounded-lg border border-ink-700 bg-ink-900 p-3 sm:mx-4">
      <div className="mx-auto" style={{ width }}>
        <ol aria-label="What changes on screen" className="mb-2 flex items-start" style={{ gap: GAP }}>
          {screens.map((screen, index) => (
            <li key={index} className="shrink-0" style={{ width: WIDTH }}>
              <p className="text-sm font-semibold text-txt-hi">{screen.title}</p>
              {screen.note && <p className="mt-0.5 text-xs leading-5 text-txt-mid">{screen.note}</p>}
            </li>
          ))}
        </ol>
        <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} className="block font-sans" role="img" aria-label="Wireframes">
          {screens.map((screen, index) => (
            <g key={index} transform={`translate(${screen.left} 0)`}>
              <rect x={1} y={1} width={WIDTH - 2} height={screen.height - 2} rx={8} fill={PAPER} stroke={INK} strokeWidth={1.5} />
              <line x1={1} y1={BAR} x2={WIDTH - 1} y2={BAR} stroke={INK} strokeWidth={1.5} />
              {[14, 26, 38].map((cx) => (
                <circle key={cx} cx={cx} cy={BAR / 2} r={3.5} fill="none" stroke={INK} />
              ))}
              {screen.shapes}
            </g>
          ))}
          {arrows.map((arrow, i) => {
            const [endX, endY] = arrow.points[arrow.points.length - 1];
            const [startX, startY] = arrow.points[0];
            const words = lines(arrow.label);
            return (
              <g key={i}>
                <polyline points={arrow.points.join(" ")} fill="none" stroke={ARROW} strokeWidth={2} strokeLinejoin="round" />
                <circle cx={startX} cy={startY} r={3.5} fill={ARROW} />
                <path d={`M${endX} ${endY}l-9 -5v10z`} fill={ARROW} />
                <text textAnchor="middle" fontSize={11} fill="#c7c7d0">
                  {words.map((line, n) => (
                    <tspan key={n} x={arrow.x} y={arrow.enterY - 7 - (words.length - 1 - n) * 13}>
                      {line}
                    </tspan>
                  ))}
                </text>
              </g>
            );
          })}
        </svg>
      </div>
    </div>
  );
}
