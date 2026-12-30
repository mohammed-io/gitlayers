// @ts-nocheck -- run with `node --test tests/diff-order.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { inDiffOrder } from "../src/pages/layer/review-hunks-model.ts";

test("hunks follow the diff's file order, then line order", () => {
  const hunks = [
    { filePath: "a.ts", start: 9 },
    { filePath: "z.ts", start: 1 },
    { filePath: "a.ts", start: 2 },
    { filePath: "gone.ts", start: 1 },
  ];
  const order = inDiffOrder(hunks, [{ path: "z.ts" }, { path: "a.ts" }]);
  assert.deepEqual(order.map((h) => `${h.filePath}:${h.start}`), ["z.ts:1", "a.ts:2", "a.ts:9", "gone.ts:1"]);
});
