// @ts-nocheck -- run with `node --test tests/layer-entries.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { layerEntries } from "../src/pages/layer/review-hunks-model.ts";

const file = { path: "a.ts", diff: "@@ -1,1 +1,2 @@\n a\n+b\n@@ -20,1 +21,2 @@\n c\n+d\n" };
const saved = (id, header, startLine, endLine) => ({ id, filePath: "a.ts", header, startLine, endLine, risks: [] });

test("lists each hunk on screen once when the saved hunks are from an older diff", () => {
  const stale = [saved("x", "@@ -1,1 +1,1 @@", 1, 1), saved("y", "@@ -1,1 +2,1 @@", 2, 2)];
  const entries = layerEntries(stale, undefined, [file]);
  assert.deepEqual(entries.map((e) => [e.start, e.source]), [[2, "summary"], [22, "summary"]]);
});

test("attaches a saved hunk to the same hunk on screen", () => {
  const entries = layerEntries([saved("y", "@@ -20,1 +21,2 @@", 21, 22)], undefined, [file]);
  assert.deepEqual(entries.map((e) => [e.key, e.source]), [["a.ts#0", "summary"], ["y", "session"]]);
});
