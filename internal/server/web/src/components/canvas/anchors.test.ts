// @ts-nocheck -- run with `node --test src/components/canvas/*.test.ts`
import test from "node:test";
import assert from "node:assert/strict";
import { buildCanvasRows } from "./rows.ts";
import { resolveAnchors, rowInRanges, rowLineNumbers } from "./anchors.ts";

const sections = [
  {
    type: "rows",
    rows: [
      { type: "ctx", oldNo: 1, newNo: 1, oldCode: "one", newCode: "one" },
      { type: "del", oldNo: 2, oldCode: "two", },
      { type: "add", newNo: 2, newCode: "two-new" },
      { type: "ctx", oldNo: 3, newNo: 3, oldCode: "three", newCode: "three" },
    ],
  },
];

test("range comment is deduped and anchored once under its end line", () => {
  const rows = buildCanvasRows(sections, "unified");
  const comment = { id: "c1", startLine: 1, endLine: 3 };
  // DiffViewer indexes a range comment under every line in the range.
  const commentsByLine = new Map([
    [1, [comment]],
    [2, [comment]],
    [3, [comment]],
  ]);
  const res = resolveAnchors(rows, commentsByLine, new Map(), new Set([2]));
  const anchored = [...res.byRow.entries()];
  assert.equal(anchored.length, 1);
  assert.equal(anchored[0][0], 3, "anchors below the last rendered line");
  assert.deepEqual(anchored[0][1].comments.map((c) => c.id), ["c1"]);
  assert.deepEqual(res.ranges, [{ start: 1, end: 3 }]);
});

test("range ending off the rendered rows anchors to the last rendered line in range", () => {
  const rows = buildCanvasRows(
    [
      {
        type: "rows",
        rows: [
          { type: "ctx", oldNo: 5, newNo: 5, oldCode: "five", newCode: "five" },
          { type: "ctx", oldNo: 6, newNo: 6, oldCode: "six", newCode: "six" },
        ],
      },
    ],
    "unified",
  );
  // Neither endpoint (1 or 9) is rendered; line 6 is the last inside [1, 9].
  const comment = { id: "c9", startLine: 1, endLine: 9 };
  const res = resolveAnchors(rows, new Map([[1, [comment]]]), new Map(), new Set());
  assert.equal(res.byRow.size, 1);
  assert.equal([...res.byRow.keys()][0], 1);
  assert.equal(res.byRow.get(1).comments[0].id, "c9");
});

test("deleted-line comment anchors on old side even when split row pairs an add", () => {
  const rows = buildCanvasRows(sections, "split");
  // split rows: [ctx1, del/add pair, ctx3]
  const delComment = { id: "d1", startLine: 10, endLine: 10 };
  const addComment = { id: "a1", startLine: 5, endLine: 5 };
  // Same numeric line on different sides is ambiguous in the map; use a
  // distinct old number to model an actual deletion-only range.
  const splitSections = [
    {
      type: "rows",
      rows: [
        { type: "del", oldNo: 10, oldCode: "gone" },
        { type: "add", newNo: 5, newCode: "fresh" },
      ],
    },
  ];
  const splitRows = buildCanvasRows(splitSections, "split");
  const res = resolveAnchors(
    splitRows,
    new Map([[10, [delComment]], [5, [addComment]]]),
    new Map(),
    new Set([5]),
  );
  assert.equal(res.byRow.size, 1);
  assert.deepEqual(
    res.byRow.get(0).comments.map((c) => c.id).sort(),
    ["a1", "d1"],
  );
  assert.ok(rows.length === 3);
});

test("deletion line claimed by an added line defers to the new side", () => {
  const rows = buildCanvasRows(sections, "unified");
  // rows: ctx1 (new1), del2 (old2), add2 (new2), ctx3 (new3)
  const comment = { id: "c", startLine: 2, endLine: 2 };
  const res = resolveAnchors(rows, new Map([[2, [comment]]]), new Map(), new Set([2]));
  assert.equal(res.byRow.size, 1);
  // add row is index 2
  assert.ok(res.byRow.has(2));
});

test("findings anchor to exact line, including old-side split deletions", () => {
  const splitRows = buildCanvasRows(
    [
      {
        type: "rows",
        rows: [{ type: "del", oldNo: 10, oldCode: "gone" }],
      },
    ],
    "split",
  );
  const finding = { id: "f1", line: 10 };
  const res = resolveAnchors(splitRows, new Map(), new Map([[10, [finding]]]), new Set());
  assert.deepEqual(
    res.byRow.get(0).findings.map((f) => f.id),
    ["f1"],
  );
});

test("composer anchors to range end and split old-side deletion row", () => {
  const rows = buildCanvasRows(sections, "unified");
  const res = resolveAnchors(rows, new Map(), new Map(), new Set([2]), {
    kind: "add",
    line: 1,
    endLine: 3,
  });
  assert.equal(res.composerRow, 3);

  const splitRows = buildCanvasRows(
    [
      {
        type: "rows",
        rows: [
          { type: "del", oldNo: 10, oldCode: "gone" },
          { type: "add", newNo: 5, newCode: "fresh" },
        ],
      },
    ],
    "split",
  );
  const delComposer = resolveAnchors(splitRows, new Map(), new Map(), new Set([5]), {
    kind: "del",
    line: 10,
  });
  assert.equal(delComposer.composerRow, 0);
});

test("row range helpers handle both split columns", () => {
  const rows = buildCanvasRows(sections, "split");
  const pair = rows[1];
  assert.deepEqual(rowLineNumbers(pair).sort((a, b) => a - b), [2, 2]);
  assert.equal(rowInRanges(pair, [{ start: 1, end: 1 }]), false);
  assert.equal(rowInRanges(pair, [{ start: 2, end: 2 }]), true);
});
