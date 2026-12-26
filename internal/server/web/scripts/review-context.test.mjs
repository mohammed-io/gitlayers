import test from "node:test";
import assert from "node:assert/strict";
import {
  entriesForLayer,
  entriesFromSummaries,
  entryFromReviewHunk,
  entryFromSummary,
  hunkLocation,
  hunkOrdinal,
  humanReviewEntries,
  humanReviewLabel,
  humanReviewLead,
  pickHunkKey,
  splitExplanation,
  stepHunkKey,
} from "../src/pages/layer/review-hunks-model.ts";

test("splitExplanation keeps one compact heading and the remaining prose", () => {
  assert.deepEqual(splitExplanation("Retry after a failed send. Line 44 sends again even when the first request succeeded."), {
    title: "Retry after a failed send.",
    body: "Line 44 sends again even when the first request succeeded.",
  });
  assert.deepEqual(splitExplanation("Single sentence only."), {
    title: "Single sentence only.",
    body: "",
  });
  assert.deepEqual(splitExplanation("  Two   lines.\nSecond part? Third.  "), {
    title: "Two lines.",
    body: "Second part? Third.",
  });
  assert.deepEqual(splitExplanation("   "), { title: "", body: "" });
});

test("summary severity alone asks for no human review", () => {
  const files = [
    {
      path: "retry.go",
      hunkSummaries: [
        { start: 40, end: 44, severity: "high", text: "Retry after a failed send. Line 44 sends again." },
        { start: 58, end: 65, severity: "low", text: "Caps the wait at two seconds." },
      ],
    },
    { path: "retry_test.go", hunkSummaries: [{ start: 72, end: 89, severity: "high", text: "Test the retry delay." }] },
    { path: "no_summaries.go" },
  ];
  const entries = entriesFromSummaries(files);
  assert.deepEqual(entries.map((e) => e.key), ["retry.go#0", "retry.go#1", "retry_test.go#0"]);
  assert.deepEqual(entries.map((e) => e.needsHumanReview), [false, false, false]);
  assert.equal(entries[0].title, "Retry after a failed send.");
  assert.equal(entries[0].body, "Line 44 sends again.");
  assert.equal(entries[0].source, "summary");
  assert.equal(entryFromSummary("a.go", { start: 5, end: 3, severity: "HIGH", text: "Reversed." }, 0).start, 3);
  assert.equal(humanReviewEntries(entries).length, 0);
});

test("session hunks map to scoped explanation entries and prefer highest risk", () => {
  const hunks = [
    {
      id: "h1",
      filePath: "retry.go",
      startLine: 40,
      endLine: 44,
      layerId: 2,
      explanation: "Retry after a failed send. Line 44 sends again even when the first request succeeded.",
      requiresAttention: true,
      risks: [
        { kind: "attention", severity: "medium", title: "Wait budget is short", detail: "Caps backoff." },
        { kind: "finding", severity: "high", title: "Payment requests can charge a customer twice.", detail: "Retry sends after success.", evidence: ["security", "payments"], refId: "F1" },
      ],
    },
    {
      id: "h2",
      filePath: "elsewhere.go",
      startLine: 1,
      endLine: 2,
      layerId: 3,
      explanation: "Other layer.",
      requiresAttention: true,
    },
    {
      id: "h3",
      filePath: "retry_test.go",
      startLine: 72,
      endLine: 89,
      layerId: 2,
      explanation: "Test the retry delay. Covers cancellation.",
      risk: "high",
    },
    {
      id: "h4",
      filePath: "retry_test.go",
      startLine: 94,
      endLine: 108,
      explanation: "Simulate a provider timeout.",
      layerId: 2,
      risk: "low",
    },
  ];
  const files = [{ path: "retry.go" }, { path: "retry_test.go" }, { path: "elsewhere.go" }];
  const entries = entriesForLayer(hunks, 2, files);
  assert.deepEqual(entries.map((e) => e.key), ["h1", "h3", "h4"]);
  const first = entries[0];
  assert.equal(first.needsHumanReview, true);
  assert.equal(first.severity, "high");
  assert.equal(first.risks[0].title, "Payment requests can charge a customer twice.");
  assert.equal(first.risks[1].title, "Wait budget is short");
  assert.equal(humanReviewLabel(first), "Payment requests can charge a customer twice.");

  const concreteFirst = entryFromReviewHunk({
    id: "h5",
    filePath: "retry.go",
    startLine: 1,
    endLine: 2,
    layerId: 2,
    explanation: "Retries.",
    requiresAttention: true,
    risks: [
      { kind: "attention", severity: "high", title: "Change flagged for human judgment" },
      { kind: "finding", severity: "high", title: "Payment requests can charge a customer twice." },
    ],
  });
  assert.equal(concreteFirst.risks[0].title, "Payment requests can charge a customer twice.");
  assert.equal(humanReviewLabel(concreteFirst), "Payment requests can charge a customer twice.");
  assert.equal(entries[2].needsHumanReview, false);
  assert.deepEqual(entriesForLayer(hunks, 9, files), []);

  // In the all-files view (no layer id), hunks scope by the supplied paths.
  const byPath = entriesForLayer(hunks, undefined, [{ path: "retry_test.go" }]);
  assert.deepEqual(byPath.map((e) => e.key), ["h3", "h4"]);
  // A hunk without layer enrichment still joins a layer by file path.
  const unlayered = { ...hunks[2], layerId: undefined };
  assert.deepEqual(
    entriesForLayer([unlayered], 2, [{ path: "retry_test.go" }]).map((e) => e.key),
    ["h3"],
  );
  const all = entriesForLayer(hunks, undefined, [{ path: "retry.go" }, { path: "retry_test.go" }]);
  assert.deepEqual(all.map((e) => e.key), ["h1", "h3", "h4"]);
  assert.equal(entryFromReviewHunk(hunks[3]).title, "Simulate a provider timeout.");
});

test("human review lead prefers the highest-severity concrete risk", () => {
  const entries = entriesForLayer(
    [
      {
        id: "a",
        filePath: "a.go",
        startLine: 1,
        endLine: 2,
        layerId: 1,
        explanation: "First. Body.",
        requiresAttention: true,
        risks: [{ kind: "attention", severity: "medium", title: "Check ordering" }],
      },
      {
        id: "b",
        filePath: "b.go",
        startLine: 4,
        endLine: 4,
        layerId: 1,
        explanation: "Second. Body.",
        requiresAttention: true,
        risks: [{ kind: "finding", severity: "critical", title: "Payment requests can charge a customer twice." }],
      },
    ],
    1,
    [{ path: "a.go" }, { path: "b.go" }],
  );
  assert.equal(humanReviewLead(entries), "Payment requests can charge a customer twice.");
  assert.equal(humanReviewLead(entriesFromSummaries([{ path: "x.go", hunkSummaries: [{ start: 1, end: 1, severity: "high", text: "Risky." }] }])), "");
  assert.equal(humanReviewLead([]), "");
});

test("hunk location and active selection follow visible lines without losing order", () => {
  const entries = entriesFromSummaries([
    {
      path: "internal/client/retry.go",
      hunkSummaries: [
        { start: 40, end: 44, severity: "high", text: "Retry." },
        { start: 58, end: 65, severity: "medium", text: "Wait." },
      ],
    },
    {
      path: "retry_test.go",
      hunkSummaries: [{ start: 72, end: 89, severity: "high", text: "Test." }],
    },
  ]);
  assert.equal(hunkLocation("retry.go", 40, 44), "retry.go:40–44");
  assert.equal(hunkLocation("retry.go", 40, 40), "retry.go:40");
  assert.equal(pickHunkKey(entries, "internal/client/retry.go", 42), "internal/client/retry.go#0");
  assert.equal(pickHunkKey(entries, "internal/client/retry.go", 46), "internal/client/retry.go#0");
  assert.equal(pickHunkKey(entries, "internal/client/retry.go", 50), "internal/client/retry.go#0");
  assert.equal(pickHunkKey(entries, "internal/client/retry.go", 58), "internal/client/retry.go#1");
  assert.equal(pickHunkKey(entries, "internal/client/retry.go", 70), "internal/client/retry.go#1");
  assert.equal(pickHunkKey(entries, "retry_test.go", 1), "retry_test.go#0");
  assert.equal(pickHunkKey(entries, "retry_test.go", 80), "retry_test.go#0");
  assert.equal(pickHunkKey(entries, "unknown.go", 80), null);
  assert.equal(pickHunkKey([], "retry.go", 1), null);

  assert.equal(hunkOrdinal(entries, "internal/client/retry.go#1"), 2);
  assert.equal(hunkOrdinal(entries, "missing"), 0);
  assert.equal(stepHunkKey(entries, null, 1), "internal/client/retry.go#0");
  assert.equal(stepHunkKey(entries, null, -1), "retry_test.go#0");
  assert.equal(stepHunkKey(entries, "retry_test.go#0", 1), "internal/client/retry.go#0");
  assert.equal(stepHunkKey(entries, "internal/client/retry.go#0", -1), "retry_test.go#0");
  assert.equal(stepHunkKey([], null, 1), null);
});
