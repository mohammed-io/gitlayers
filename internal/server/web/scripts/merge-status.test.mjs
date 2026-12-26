import test from "node:test";
import assert from "node:assert/strict";
import { mergeStatus } from "../src/lib/merge-status.ts";

const ready = { state: "open", canWrite: true, mergeable: "mergeable", isDraft: false, reviewDecision: "", mergeState: "clean", checks: [] };
const seen = (patch) => {
  const s = mergeStatus({ ...ready, ...patch });
  return [s.icon, s.tone, s.canMerge];
};

test("a clean pull request gets a green check, a failing optional check a gray one", () => {
  assert.deepEqual(seen({}), ["check", "green", true]);
  assert.deepEqual(seen({ checks: [{ state: "failure" }], mergeState: "unstable" }), ["check", "gray", true]);
});

test("conflicts, missing access and required approval block merging", () => {
  assert.deepEqual(seen({ mergeable: "conflicting" }), ["cross", "red", false]);
  assert.deepEqual(seen({ canWrite: false }), ["lock", "gray", false]);
  assert.deepEqual(seen({ reviewDecision: "review_required", mergeState: "blocked" }), ["clock", "amber", false]);
  assert.deepEqual(seen({ isDraft: true }), ["draft", "gray", false]);
});
