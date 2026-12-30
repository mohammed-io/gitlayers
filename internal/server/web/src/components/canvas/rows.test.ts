// @ts-nocheck -- run with `node --test src/components/canvas/*.test.ts`
import test from "node:test";
import assert from "node:assert/strict";
import {
  LINE_HEIGHT,
  buildCanvasRows,
  measureRows,
  charWidth,
  rowHeightOf,
  wrapExtras,
  wrapSegments,
} from "./rows.ts";
import { createRowOffsets } from "./vertical.ts";

function sampleSections() {
  return [
    {
      type: "rows",
      rows: [
        { type: "ctx", oldNo: 1, newNo: 1, oldCode: "const a = 1;", newCode: "const a = 1;" },
        { type: "del", oldNo: 2, oldCode: "const b = 2;" },
        { type: "add", newNo: 2, newCode: "const b = 3;" },
        { type: "ctx", oldNo: 3, newNo: 3, oldCode: "\treturn a;", newCode: "\treturn a;" },
      ],
    },
  ];
}

test("buildCanvasRows expands tabs and pairs split rows", () => {
  const unified = buildCanvasRows(sampleSections(), "unified");
  assert.equal(unified.length, 4);
  assert.equal(unified[3].text, "        return a;");

  const split = buildCanvasRows(sampleSections(), "split");
  // ctx + paired del/add + ctx
  assert.equal(split.length, 3);
  assert.equal(split[1].kind, "del");
  assert.equal(split[1].oldNo, 2);
  assert.equal(split[1].right.kind, "add");
  assert.equal(split[1].right.newNo, 2);
});

test("measureRows keeps short unified diffs container-wide", () => {
  const rows = buildCanvasRows(sampleSections(), "unified");
  const m = measureRows(rows, 900);
  assert.equal(m.contentWidth, Math.ceil(900));
  assert.equal(m.splitMid, 0);
  assert.equal(m.codeBudget, Math.ceil(900) - m.gutterWidth);
});

test("measureRows wraps long unified lines instead of scrolling sideways", () => {
  const long = "x".repeat(240);
  const rows = buildCanvasRows(
    [
      {
        type: "rows",
        rows: [{ type: "add", newNo: 1, newCode: long }],
      },
    ],
    "unified",
  );
  const m = measureRows(rows, 400);
  const cw = charWidth();
  assert.equal(m.contentWidth, 400);
  assert.ok(m.lineCounts[0] > 1);
  assert.equal(rowHeightOf(m, 0), m.lineCounts[0] * LINE_HEIGHT);
  assert.equal(m.totalHeight, rowHeightOf(m, 0));
  assert.ok(m.gutterWidth + m.leftCols * cw <= 400, "each wrapped line fits");
});

test("wrapSegments breaks at a late space and hard-breaks otherwise", () => {
  const text = "aaaaaaaa bbbbb";
  assert.deepEqual(wrapSegments(text, 10), [
    { start: 0, end: 9 },
    { start: 9, end: 14 },
  ]);
  assert.deepEqual(wrapSegments("x".repeat(25), 10), [
    { start: 0, end: 10 },
    { start: 10, end: 20 },
    { start: 20, end: 25 },
  ]);
  assert.deepEqual(wrapSegments("", 10), [{ start: 0, end: 0 }]);
});

test("wrapSegments covers the text exactly once within the column limit", () => {
  const text = "const handler = async (request, response) => { return response.json(data) };";
  for (const cols of [1, 5, 13, 40]) {
    const segs = wrapSegments(text, cols);
    assert.equal(segs[0].start, 0);
    assert.equal(segs.at(-1).end, text.length);
    segs.forEach((s, i) => {
      assert.ok(s.end - s.start <= cols, `segment ${i} wider than ${cols}`);
      if (i > 0) assert.equal(s.start, segs[i - 1].end);
    });
  }
});

test("measureRows split keeps two equal fixed halves and never widens for long cells", () => {
  const shortRows = buildCanvasRows(sampleSections(), "split");
  const fit = measureRows(shortRows, 1000);
  assert.equal(fit.contentWidth, 1000);
  assert.equal(fit.splitMid, 500);

  const longRows = buildCanvasRows(
    [
      {
        type: "rows",
        rows: [
          { type: "del", oldNo: 1, oldCode: "a".repeat(240) },
          { type: "add", newNo: 1, newCode: "b".repeat(240) },
        ],
      },
    ],
    "split",
  );
  const wrapped = measureRows(longRows, 600);
  assert.equal(wrapped.contentWidth, 600);
  assert.equal(wrapped.splitMid, 300);
  assert.ok(wrapped.lineCounts[0] > 1, "long cells wrap instead of widening");
  // Each visual line fits its half's code columns.
  for (const seg of wrapSegments("a".repeat(240), wrapped.leftCols)) {
    assert.ok(seg.end - seg.start <= wrapped.leftCols);
  }
  assert.ok(wrapped.leftCols * charWidth() + wrapped.gutterWidth + 12 <= 300);
  assert.ok(wrapped.rightCols * charWidth() + wrapped.gutterWidth + 12 <= 300);
});

test("split rows grow to their tallest wrapped cell and push later rows down", () => {
  const rows = buildCanvasRows(
    [
      {
        type: "rows",
        rows: [
          { type: "ctx", oldNo: 1, newNo: 1, oldCode: "short", newCode: "short" },
          { type: "del", oldNo: 2, oldCode: "c".repeat(200) },
          { type: "add", newNo: 2, newCode: "tiny" },
          { type: "ctx", oldNo: 3, newNo: 3, oldCode: "tail", newCode: "tail" },
        ],
      },
    ],
    "split",
  );
  const m = measureRows(rows, 600);
  const tall = m.lineCounts[1];
  assert.ok(tall > 1);
  assert.equal(rowHeightOf(m, 0), LINE_HEIGHT);
  assert.equal(rowHeightOf(m, 1), tall * LINE_HEIGHT);
  const offsets = createRowOffsets(rows.length, LINE_HEIGHT, wrapExtras(m));
  assert.equal(offsets.top(2), LINE_HEIGHT + tall * LINE_HEIGHT);
  assert.equal(offsets.top(3), offsets.top(2) + LINE_HEIGHT);
  assert.equal(offsets.totalHeight, m.totalHeight);
});

test("split mode still detected when the diff starts with a collapsed bar", () => {
  const rows = buildCanvasRows(
    [
      { type: "collapsed", count: 40 },
      { type: "rows", rows: [{ type: "ctx", oldNo: 41, newNo: 41, oldCode: "a", newCode: "a" }] },
    ],
    "split",
  );
  assert.ok(measureRows(rows, 800).splitMid > 0);
});

test("added-only and deleted-only files put code in the same column", () => {
  const row = (kind: "add" | "del", n: number) => ({ kind, oldNo: kind === "del" ? n : 0, newNo: kind === "add" ? n : 0, text: "x" });
  const added = measureRows([row("add", 12)] as never, 800);
  const deleted = measureRows([row("del", 12)] as never, 800);
  assert.equal(added.gutterWidth, deleted.gutterWidth);
  assert.ok(added.gutterWidth < measureRows([row("add", 12), row("del", 12)] as never, 800).gutterWidth);
});

test("split mode draws a new file at full width", () => {
  const sections = [{ type: "rows", rows: [{ type: "add", newNo: 1, oldCode: "", newCode: "x" }] }];
  assert.ok(buildCanvasRows(sections as never, "split").every((r) => r.right === undefined));
});
