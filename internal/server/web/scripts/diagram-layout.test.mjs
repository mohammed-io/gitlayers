import test from "node:test";
import assert from "node:assert/strict";
import {
  SEQ_LAYOUT,
  layoutSequenceDiagram,
  wrapLabel,
} from "../src/pages/layer/diagram-layout.ts";

const diagram = (participants, messages) => ({
  title: "Recording flow",
  participants: participants.map((name) => ({ name })),
  messages,
});

test("wrapLabel keeps every line within the width budget and never drops words", () => {
  assert.deepEqual(wrapLabel("", 200), [""]);
  assert.deepEqual(wrapLabel("seal the segment", 300), ["seal the segment"]);
  const long = "seal and upload the open segment once the rotation threshold hits";
  const lines = wrapLabel(long, 160);
  assert.ok(lines.length > 1);
  for (const line of lines) assert.ok(line.length * SEQ_LAYOUT.charWidth <= 160);
  assert.equal(lines.join(" ").replace(/\s+/g, ""), long.replace(/\s+/g, ""));
});

test("wrapLabel splits a single huge token instead of overflowing the canvas", () => {
  const lines = wrapLabel("supercalifragilisticexpialidocious", 80);
  assert.ok(lines.length > 1);
  for (const line of lines) assert.ok(line.length * SEQ_LAYOUT.charWidth <= 80);
  assert.equal(lines.join(""), "supercalifragilisticexpialidocious");
});

test("participant boxes fit the canvas and never collide", () => {
  const participants = [
    "Setup panel",
    "RecorderProject",
    "WebCodecs backend",
    "Segments API",
    "Upload coordinator",
    "Reviewer",
  ];
  const layout = layoutSequenceDiagram(diagram(participants, []));
  assert.equal(layout.xs.length, participants.length);
  for (const x of layout.xs) {
    assert.ok(x - layout.boxWidth / 2 >= 0);
    assert.ok(x + layout.boxWidth / 2 <= layout.width);
  }
  for (let i = 1; i < layout.xs.length; i += 1) {
    assert.ok(layout.xs[i] - layout.xs[i - 1] >= layout.boxWidth + 20);
  }
});

test("a single participant is centered without division by zero", () => {
  const layout = layoutSequenceDiagram(diagram(["Solo"], []));
  assert.equal(layout.xs.length, 1);
  assert.equal(layout.xs[0], layout.width / 2);
  assert.equal(layout.height, SEQ_LAYOUT.top + SEQ_LAYOUT.boxHeight + 80);
  assert.deepEqual(layout.rows, []);
});

test("message labels wrap to the available lifeline span and stay inside the row", () => {
  const layout = layoutSequenceDiagram(
    diagram(
      ["Setup panel", "RecorderProject", "WebCodecs backend", "Segments API"],
      [
        { from: 0, to: 1, label: "start recording at the measured source dimensions" },
        { from: 1, to: 3, label: "seal and upload the open segment once the rotation threshold hits" },
      ],
    ),
  );
  assert.equal(layout.rows.length, 2);
  for (const row of layout.rows) {
    assert.ok(row.lines.length >= 1);
    for (const line of row.lines) {
      assert.ok(line.length * SEQ_LAYOUT.charWidth <= row.maxLabelWidth + 0.001);
    }
  }
  assert.ok(layout.rows[0].lines.length > 1, "narrow span wraps its label");
  assert.ok(layout.rows[0].textY < layout.rows[0].y, "first row text sits above its arrow");
  assert.ok(layout.rows[1].textY > layout.rows[0].y, "rows flow downward");
  assert.ok(layout.height > layout.rows[1].y);
});

test("a self message extends the canvas and wraps beside the loop", () => {
  const layout = layoutSequenceDiagram(
    diagram(
      ["Setup panel", "RecorderProject"],
      [
        {
          from: 1,
          to: 1,
          self: true,
          label: "rotate the active segment after the measured time delta lands",
        },
      ],
    ),
  );
  const row = layout.rows[0];
  assert.ok(layout.width > SEQ_LAYOUT.minWidth, "canvas grows for the right-hand label");
  assert.equal(row.textAnchor, "start");
  assert.equal(row.textX, row.x1 + SEQ_LAYOUT.selfOffset);
  assert.ok(row.textX + row.maxLabelWidth <= layout.width);
  for (const line of row.lines) {
    assert.ok(line.length * SEQ_LAYOUT.charWidth <= row.maxLabelWidth + 0.001);
  }
  assert.ok(layout.height >= row.y + 26);
});

test("longer or extra messages increase the layout height", () => {
  const base = layoutSequenceDiagram(
    diagram(["A", "B"], [{ from: 0, to: 1, label: "short" }]),
  );
  const wrapped = layoutSequenceDiagram(
    diagram(
      ["A", "B", "C", "D"],
      [{ from: 0, to: 1, label: "a much longer label that has to wrap across multiple lines in the diagram" }],
    ),
  );
  const extra = layoutSequenceDiagram(
    diagram(["A", "B"], [
      { from: 0, to: 1, label: "short" },
      { from: 1, to: 0, label: "reply" },
    ]),
  );
  assert.ok(wrapped.height > base.height);
  assert.ok(extra.height > base.height);
});

test("unknown participant indexes fall back to the margin without throwing", () => {
  const layout = layoutSequenceDiagram(
    diagram(["Only"], [
      { from: 5, to: 9, label: "orphan" },
      { from: 7, to: 7, self: true, label: "orphan self" },
    ]),
  );
  assert.equal(layout.rows.length, 2);
  assert.equal(layout.rows[0].x1, SEQ_LAYOUT.margin);
  assert.equal(layout.rows[0].x2, SEQ_LAYOUT.margin);
  assert.ok(layout.height > 0);
});
