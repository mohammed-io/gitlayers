// @ts-nocheck -- run with `node --test src/lib/explain-hunk.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { EXPLAIN_QUESTION, splitExplain } from "./explain-hunk.ts";

test("the newest explanation is kept apart from the reviewer's questions", () => {
  const first = { id: 1, body: EXPLAIN_QUESTION };
  const own = { id: 2, body: "why?" };
  const retry = { id: 3, body: EXPLAIN_QUESTION };
  assert.deepEqual(splitExplain([first, own, retry]), { explain: retry, asked: [own] });
  assert.deepEqual(splitExplain([own]), { explain: undefined, asked: [own] });
});
