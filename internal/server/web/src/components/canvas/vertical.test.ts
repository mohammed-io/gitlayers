// @ts-nocheck -- run with `node --test src/components/canvas/*.test.ts`
import test from "node:test";
import assert from "node:assert/strict";
import {
  MAX_SCROLL_HEIGHT,
  scrollOffsetForVirtual,
  verticalMapping,
  virtualOffset,
  visibleRowWindow,
  createRowOffsets,
} from "./vertical.ts";

test("ordinary files map 1:1", () => {
  const m = verticalMapping(5000, 800);
  assert.equal(m.scrollHeight, 5000);
  assert.equal(m.ratio, 1);
  assert.equal(virtualOffset(m, 1200), 1200);
  assert.equal(scrollOffsetForVirtual(m, 1200), 1200);
  assert.equal(virtualOffset(m, 99999), 4200);
});

test("huge files compress spacer height but preserve virtual range", () => {
  const total = 44_000_000;
  const viewport = 800;
  const m = verticalMapping(total, viewport);
  assert.equal(m.scrollHeight, MAX_SCROLL_HEIGHT);
  assert.ok(m.ratio > 1);
  const scrollTravel = m.scrollHeight - viewport;
  const virtualTravel = total - viewport;
  assert.ok(Math.abs(virtualOffset(m, scrollTravel) - virtualTravel) < 1e-6);
  for (const offset of [0, 1, 12345, scrollTravel / 3, scrollTravel]) {
    const vo = virtualOffset(m, offset);
    const back = scrollOffsetForVirtual(m, vo);
    assert.ok(Math.abs(back - offset) < 1e-6, `round trip ${offset}`);
  }
});

test("huge row counts stay within line-height windows at both ends", () => {
  const rowCount = 2_000_000;
  const lh = 22;
  const viewport = 800;
  const top = visibleRowWindow(rowCount, lh, viewport, 0, 30);
  assert.equal(top.first, 0);
  assert.ok(top.last >= 36);

  const endVirtual = rowCount * lh - viewport;
  const bottom = visibleRowWindow(rowCount, lh, viewport, endVirtual, 30);
  assert.equal(bottom.last, rowCount - 1);
  assert.ok(bottom.offset === endVirtual);
  const yLast = bottom.last * lh - bottom.offset;
  assert.ok(yLast >= 0 && yLast < viewport);
});

test("empty viewport yields an empty window", () => {
  assert.deepEqual(visibleRowWindow(0, 22, 800, 0), { first: 0, last: -1, offset: 0 });
  assert.deepEqual(visibleRowWindow(10, 22, 0, 0), { first: 0, last: -1, offset: 0 });
});

test("sparse overlay heights shift following rows and resolve row positions", () => {
  const offsets = createRowOffsets(5, 22, new Map([[1, 40], [3, 18]]));
  assert.deepEqual([0, 1, 2, 3, 4, 5].map((i) => offsets.top(i)), [0, 22, 84, 106, 146, 168]);
  assert.equal(offsets.totalHeight, 168);
  assert.deepEqual(offsets.window(84, 22, 0), { first: 2, last: 2, offset: 84 });
});

test("row offsets stay sparse for large files", () => {
  const offsets = createRowOffsets(1_000_000, 22, new Map([[900_000, 100]]));
  assert.equal(offsets.top(900_001), 19_800_122);
  assert.equal(offsets.totalHeight, 22_000_100);
});
