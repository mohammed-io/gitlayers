// @ts-nocheck -- run with `node --test tests/changed-range.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { changedRange } from "../src/pages/layer/review-hunks-model.ts";

const file = { path: "a.ts", diff: "@@ -10,7 +10,7 @@\n a\n b\n c\n-old\n+new\n e\n f\n g\n" };

test("a hunk is named by its changed lines, not the context around them", () => {
  assert.deepEqual(changedRange([file], "a.ts", 10, 16), { start: 13, end: 13 });
});

test("a file without a diff keeps the range it was given", () => {
  assert.deepEqual(changedRange([file], "b.ts", 4, 9), { start: 4, end: 9 });
});
