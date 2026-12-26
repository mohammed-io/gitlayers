import test from "node:test";
import assert from "node:assert/strict";
import {
  ApiError,
  effectiveVerification,
  evidenceOf,
  formatWhen,
  mergeEvidence,
  questionState,
  rangeLabel,
  requestAskQuestion,
  requestHunks,
  requestVerifyFeedback,
  verificationLabel,
} from "../src/lib/feedback-evidence.ts";

const jsonResponse = (body, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });

test("verification normalizes agent evidence and treats legacy applies as pending", () => {
  assert.equal(effectiveVerification({}), null);
  assert.equal(effectiveVerification({ appliedAt: "2026-01-01T00:00:00Z" }), "pending");
  assert.equal(effectiveVerification({ appliedNote: "guard added" }), "pending");
  assert.equal(effectiveVerification({ testEvidence: "go test ./... — PASS" }), "pending");
  assert.equal(
    effectiveVerification({ appliedAt: "2026-01-01T00:00:00Z", verification: "verified" }),
    "verified",
  );
  assert.equal(
    effectiveVerification({ appliedAt: "2026-01-01T00:00:00Z", verification: "reopened" }),
    "reopened",
  );
  assert.equal(
    effectiveVerification({ appliedAt: "2026-01-01T00:00:00Z", verification: "bogus" }),
    "pending",
  );
  assert.equal(verificationLabel("pending"), "Verification pending");
  assert.equal(verificationLabel("verified"), "Verified ✓");
  assert.equal(verificationLabel("reopened"), "Reopened");
  assert.equal(verificationLabel(null), "");
});

test("live feedback evidence wins while missing live fields keep fallback evidence", () => {
  const fallback = {
    appliedAt: "t1",
    appliedNote: "added guard",
    testEvidence: "go test ./... — PASS",
    verification: "pending",
  };
  const live = {
    appliedAt: "t1",
    appliedNote: "added guard",
    testEvidence: "go test ./... — PASS",
    verification: "verified",
    verificationNote: "  tests pass  ",
    verifiedAt: "t2",
  };
  const merged = mergeEvidence(fallback, live);
  assert.equal(merged.verification, "verified");
  assert.equal(merged.verificationNote, "tests pass");
  assert.equal(merged.verifiedAt, "t2");
  assert.equal(merged.testEvidence, "go test ./... — PASS");
  assert.deepEqual(evidenceOf({ appliedNote: "  ", testEvidence: " ok " }), {
    appliedAt: undefined,
    appliedNote: undefined,
    testEvidence: "ok",
    verification: undefined,
    verificationNote: undefined,
    verifiedAt: undefined,
  });
});

test("question state recognizes answered status or an answer object", () => {
  assert.equal(questionState({ status: "open" }), "open");
  assert.equal(questionState({ status: "answered" }), "answered");
  assert.equal(
    questionState({
      status: "open",
      answer: { explanationId: "e1", body: "because" },
    }),
    "answered",
  );
  assert.equal(rangeLabel(0, 0), "This file");
  assert.equal(rangeLabel(41, 43), "Lines 41–43");
  assert.equal(rangeLabel(9, 9), "Line 9");
  assert.equal(formatWhen("not-a-date"), "not-a-date");
  assert.equal(formatWhen(undefined), "");
  assert.notEqual(formatWhen("2026-01-02T03:04:05Z"), "");
});

test("ask question posts JSON to the hunk questions endpoint", async () => {
  const calls = [];
  const fetchImpl = async (url, init) => {
    calls.push({ url, init });
    return jsonResponse({
      question: { id: "q1", body: "Why twice?", status: "open" },
      progress: { openQuestions: 1 },
    }, 201);
  };
  const res = await requestAskQuestion(
    "proj",
    "sess",
    "hunk 1",
    "  Why twice?  ",
    fetchImpl,
  );
  assert.equal(res.question.id, "q1");
  assert.equal(calls.length, 1);
  assert.equal(
    calls[0].url,
    "/api/projects/proj/sessions/sess/hunks/hunk%201/questions",
  );
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.headers["Content-Type"], "application/json");
  assert.deepEqual(JSON.parse(calls[0].init.body), { question: "Why twice?" });
});

test("verify feedback sends verified/reopened and only includes a non-empty note", async () => {
  const calls = [];
  const fetchImpl = async (url, init) => {
    calls.push({ url, init });
    const body = JSON.parse(init.body);
    return jsonResponse({
      status: body.status,
      commentId: "c1",
      resolved: body.status === "verified",
      verification: body.status,
      verificationNote: body.note,
    });
  };
  await requestVerifyFeedback("p", "s", "c/1", "verified", "  looks good  ", fetchImpl);
  assert.equal(calls[0].url, "/api/projects/p/sessions/s/feedback/c%2F1/verify");
  assert.equal(calls[0].init.method, "POST");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    status: "verified",
    note: "looks good",
  });

  await requestVerifyFeedback("p", "s", "c1", "reopened", "   ", fetchImpl);
  assert.deepEqual(JSON.parse(calls[1].init.body), { status: "reopened" });
});

test("hunks fetch and API errors surface status + server message", async () => {
  const hunks = await requestHunks("p", "s", async (url, init) => {
    assert.equal(url, "/api/projects/p/sessions/s/hunks");
    assert.equal(init.method, "GET");
    return jsonResponse({
      sessionId: "s",
      hunks: [{ id: "h1", questions: [{ id: "q1", body: "Why?", status: "answered", answer: { explanationId: "e1", body: "Because" } }] }],
    });
  });
  assert.equal(hunks.hunks[0].questions[0].answer.body, "Because");

  await assert.rejects(
    () =>
      requestVerifyFeedback("p", "s", "c1", "verified", undefined, async () =>
        jsonResponse({ error: "only applied feedback can be verified" }, 409),
      ),
    (err) =>
      err instanceof ApiError &&
      err.status === 409 &&
      err.message === "only applied feedback can be verified",
  );

  await assert.rejects(
    () =>
      requestAskQuestion("p", "s", "h1", "Why?", async () =>
        new Response("boom", { status: 500 }),
      ),
    (err) => err instanceof ApiError && err.status === 500 && err.message === "boom",
  );
});
