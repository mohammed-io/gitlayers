import type { Diagram, DiagramMessage } from "../../types";

// ---------- sequence diagram geometry ----------

export const SEQ_LAYOUT = {
  minWidth: 620,
  margin: 120,
  top: 16,
  boxHeight: 40,
  lineHeight: 18,
  fontSize: 13,
  charWidth: 7.4,
  selfLabelMax: 240,
  selfOffset: 56,
  minLabelWidth: 120,
} as const;

export type SequenceRow = {
  message: DiagramMessage;
  lines: string[];
  /** Lifeline coordinates of the message endpoints. */
  x1: number;
  x2: number;
  /** Arrow line (or self-loop top) vertical position. */
  y: number;
  textX: number;
  /** Baseline of the first wrapped label line. */
  textY: number;
  textAnchor: "start" | "middle";
  maxLabelWidth: number;
};

export type SequenceLayout = {
  width: number;
  height: number;
  boxWidth: number;
  xs: number[];
  rows: SequenceRow[];
};

/**
 * Greedy word wrap measured in approximate character widths. A single word
 * longer than the line is split so labels can never overflow the SVG.
 */
export function wrapLabel(
  text: string,
  maxWidth: number,
  charWidth: number = SEQ_LAYOUT.charWidth,
): string[] {
  const maxChars = Math.max(8, Math.floor(maxWidth / charWidth));
  const words = text.trim().split(/\s+/).filter(Boolean);
  if (words.length === 0) return [""];

  const lines: string[] = [];
  let line = "";
  for (const raw of words) {
    let word = raw;
    while (word.length > maxChars) {
      if (line) {
        lines.push(line);
        line = "";
      }
      lines.push(word.slice(0, maxChars));
      word = word.slice(maxChars);
    }
    if (!word) continue;
    if (!line) {
      line = word;
    } else if (line.length + 1 + word.length <= maxChars) {
      line += ` ${word}`;
    } else {
      lines.push(line);
      line = word;
    }
  }
  if (line) lines.push(line);
  return lines.length ? lines : [""];
}

/**
 * Pure sequence-diagram layout: participant spacing ensures boxes never
 * collide, message labels wrap to the distance available between lifelines,
 * and self-message labels extend the canvas rather than clipping at the edge.
 */
export function layoutSequenceDiagram(diagram: Diagram): SequenceLayout {
  const participants = diagram.participants;
  const count = participants.length;
  const maxNameLength = Math.max(8, ...participants.map((p) => p.name.length));
  const boxWidth = Math.max(150, Math.ceil(maxNameLength * 8.2 + 24));
  const minStep = boxWidth + 28;
  const margin = Math.max(SEQ_LAYOUT.margin, boxWidth / 2 + 30);
  const baseWidth =
    count > 1
      ? Math.max(SEQ_LAYOUT.minWidth, margin * 2 + (count - 1) * Math.max(215,minStep))
      : Math.max(SEQ_LAYOUT.minWidth,margin * 2);
  const step = count > 1 ? (baseWidth - margin * 2) / (count - 1) : 0;
  const xs = participants.map((_, index) =>
    count > 1 ? margin + index * step : baseWidth / 2,
  );

  let width = baseWidth;
  for (const message of diagram.messages) {
    if (!message.self) continue;
    const fromX = xs[message.from] ?? SEQ_LAYOUT.margin;
    width = Math.max(
      width,
      fromX + SEQ_LAYOUT.selfOffset + SEQ_LAYOUT.selfLabelMax + 24,
    );
  }

  const rows: SequenceRow[] = [];
  let cursor = SEQ_LAYOUT.top + SEQ_LAYOUT.boxHeight + 20;
  for (const message of diagram.messages) {
    const x1 = xs[message.from] ?? SEQ_LAYOUT.margin;
    const x2 = xs[message.to] ?? SEQ_LAYOUT.margin;
    if (message.self) {
      const textX = x1 + SEQ_LAYOUT.selfOffset;
      const maxLabelWidth = Math.max(
        SEQ_LAYOUT.minLabelWidth,
        Math.min(SEQ_LAYOUT.selfLabelMax, width - textX - 16),
      );
      const lines = wrapLabel(message.label, maxLabelWidth);
      const y = cursor;
      const textY = y + 14;
      rows.push({
        message,
        lines,
        x1,
        x2: x1,
        y,
        textX,
        textY,
        textAnchor: "start",
        maxLabelWidth,
      });
      const loopBottom = y + 26;
      const textBottom = textY + (lines.length - 1) * SEQ_LAYOUT.lineHeight;
      cursor = Math.max(loopBottom, textBottom) + 32;
    } else {
      const span = Math.abs(x2 - x1);
      const maxLabelWidth = Math.max(
        SEQ_LAYOUT.minLabelWidth,
        span - 28,
      );
      const lines = wrapLabel(message.label, maxLabelWidth);
      const textY = cursor + 14;
      const lastBaseline = textY + (lines.length - 1) * SEQ_LAYOUT.lineHeight;
      const y = lastBaseline + 12;
      rows.push({
        message,
        lines,
        x1,
        x2,
        y,
        textX: (x1 + x2) / 2,
        textY,
        textAnchor: "middle",
        maxLabelWidth,
      });
      cursor = y + 40;
    }
  }

  const height = Math.max(cursor + 8, SEQ_LAYOUT.top + SEQ_LAYOUT.boxHeight + 80);
  return { width, height, boxWidth, xs, rows };
}
