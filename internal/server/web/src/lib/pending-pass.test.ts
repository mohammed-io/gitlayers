// @ts-nocheck -- run with `node --test src/lib/pending-pass.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { isGenerating, pendingPass } from "./pending-pass.ts";

test("a pass is queued only while a run is live", () => {
  assert.equal(pendingPass("running", false), "queued");
  assert.equal(pendingPass("running", true), "queued");
  assert.equal(pendingPass("done", false), "not-run");
  assert.equal(pendingPass("done", true), "hidden");
});

test("a run still being set up counts as generating", () => {
  assert.equal(isGenerating("pending"), true);
  assert.equal(isGenerating("done"), false);
  assert.equal(pendingPass("pending", true), "queued");
});
