// @ts-nocheck -- run with `node --test src/lib/*.test.ts`
import test from "node:test";
import assert from "node:assert/strict";
import {
  conversationTimeline,
  lineRangeLabel,
  reviewStateLabel,
  reviewThreads,
  threadsByFile,
} from "./pull-conversation.ts";

const user = { login: "dave" };

function inline(overrides) {
  return {
    id: 1,
    author: user,
    body: "",
    path: "a.go",
    createdAt: "2026-01-01T10:00:00Z",
    ...overrides,
  };
}

test("replies join the thread of their root, following reply chains", () => {
  const root = inline({ id: 1, line: 3 });
  const reply = inline({ id: 2, inReplyToId: 1, createdAt: "2026-01-01T11:00:00Z" });
  const nested = inline({ id: 3, inReplyToId: 2, createdAt: "2026-01-01T12:00:00Z" });

  const threads = reviewThreads([nested, reply, root]);

  assert.equal(threads.length, 1);
  assert.equal(threads[0].root.id, 1);
  assert.deepEqual(
    threads[0].replies.map((c) => c.id),
    [2, 3],
    "replies keep time order",
  );
});

test("a reply whose parent is missing becomes its own thread, not dropped", () => {
  const orphan = inline({ id: 9, inReplyToId: 404, line: 5 });

  const threads = reviewThreads([orphan]);

  assert.equal(threads.length, 1);
  assert.equal(threads[0].root.id, 9);
  assert.deepEqual(threads[0].replies, []);
});

test("reply cycles terminate and every comment appears once", () => {
  const a = inline({ id: 1, inReplyToId: 2 });
  const b = inline({ id: 2, inReplyToId: 1, createdAt: "2026-01-01T11:00:00Z" });

  const threads = reviewThreads([a, b]);
  const seen = threads.flatMap((t) => [t.root.id, ...t.replies.map((c) => c.id)]);

  assert.deepEqual(seen.sort(), [1, 2]);
});

test("threads group by file path, files sorted by path", () => {
  const files = threadsByFile([
    inline({ id: 1, path: "z.go", line: 1 }),
    inline({ id: 2, path: "a.go", line: 9 }),
    inline({ id: 3, path: "a.go", line: 2, createdAt: "2026-01-01T09:00:00Z" }),
  ]);

  assert.deepEqual(
    files.map((f) => [f.path, f.threads.map((t) => t.root.id)]),
    [
      ["a.go", [3, 2]],
      ["z.go", [1]],
    ],
  );
});

test("line labels show single lines, ranges, and outdated anchors", () => {
  assert.equal(lineRangeLabel(inline({ line: 3 })), "L3");
  assert.equal(lineRangeLabel(inline({ startLine: 2, line: 3 })), "L2–3");
  assert.equal(lineRangeLabel(inline({ startLine: 5, line: 3 })), "L3–5", "reversed range is normalised");
  assert.equal(lineRangeLabel(inline({ startLine: 3, line: 3 })), "L3");
  assert.equal(lineRangeLabel(inline({ originalLine: 7 })), "L7 (outdated)");
  assert.equal(lineRangeLabel(inline({})), "");
});

test("timeline interleaves comments and reviews oldest first and keeps state-only reviews", () => {
  const items = conversationTimeline({
    number: 1,
    url: "https://github.com/acme/widget/pull/1",
    comments: [{ id: 1, author: user, body: "later", createdAt: "2026-01-03T00:00:00Z" }],
    reviews: [
      { id: 2, author: user, state: "APPROVED", body: "", submittedAt: "2026-01-02T00:00:00Z" },
      { id: 3, author: user, state: "COMMENTED", body: "first", submittedAt: "2025-12-31T00:00:00Z" },
    ],
    reviewComments: [],
  });

  assert.deepEqual(
    items.map((item) => `${item.kind}:${item.kind === "comment" ? item.comment.id : item.review.id}`),
    ["review:3", "review:2", "comment:1"],
  );
});

test("review states read as plain words, unknown states are humanised", () => {
  assert.equal(reviewStateLabel("CHANGES_REQUESTED"), "requested changes");
  assert.equal(reviewStateLabel("APPROVED"), "approved");
  assert.equal(reviewStateLabel("SOMETHING_NEW"), "something new");
});
