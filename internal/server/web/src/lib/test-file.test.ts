// @ts-nocheck -- run with `node --test src/lib/test-file.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { foldGroups, isAllTest } from "./test-file.ts";

test("only a change made entirely of test lines is a test file", () => {
  assert.equal(isAllTest({ added: 5, deleted: 1, testAdded: 5, testDeleted: 1 }), true);
  assert.equal(isAllTest({ added: 5, deleted: 1, testAdded: 3, testDeleted: 1 }), false);
  assert.equal(isAllTest({ added: 5, deleted: 0 }), false);
  assert.equal(isAllTest({ added: 0, deleted: 0 }), false);
});

test("each half collapses while any of it is open, then expands", () => {
  const files = [
    { path: "a_test.go", added: 1, deleted: 0, testAdded: 1 },
    { path: "a.go", added: 1, deleted: 0 },
    { path: "b.go", added: 1, deleted: 0 },
  ];
  assert.deepEqual(foldGroups(files, (p) => p !== "b.go"), [
    { name: "tests", paths: ["a_test.go"], collapse: false },
    { name: "code", paths: ["a.go", "b.go"], collapse: true },
  ]);
  assert.deepEqual(foldGroups(files.slice(1), () => false).map((g) => g.name), ["code"]);
});
