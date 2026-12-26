import test from "node:test";
import assert from "node:assert/strict";
import {
  DEFAULT_PUBLISH_TRANSPORT,
  GitHubPublishApiError,
  PUBLISH_ATTRIBUTION,
  buildPublishRequest,
  canRetryPublish,
  coordinateErrorLine,
  coordinateReasonLabel,
  prTargetError,
  publishErrorHint,
  publishFormError,
  publishResultSummary,
  publishStatusLabel,
  requestPublishGitHubComments,
  resultStatusLabel,
  selectPublishCommentIds,
  suggestedPR,
  transportLabel,
  unresolvedFeedbackIds,
} from "../src/lib/github-publish.ts";

const jsonResponse = (body, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });

test("PR target accepts a number or GitHub PR URL and ignores subpaths/fragments", () => {
  assert.equal(prTargetError("123"), null);
  assert.equal(prTargetError("  https://github.com/acme/widgets/pull/42/files?w=1#diff-1  "), null);
  assert.equal(prTargetError(""), "Enter a pull request number or GitHub pull request URL.");
  assert.match(prTargetError("0"), /positive number/);
  assert.match(prTargetError("https://gitlab.com/acme/widgets/pull/42"), /GitHub/);
  assert.match(prTargetError("https://github.com/acme/widgets/pull/"), /GitHub pull request/);
  assert.match(prTargetError("not a pr"), /Use a PR number/);
  assert.equal(DEFAULT_PUBLISH_TRANSPORT, "gh");
  assert.equal(PUBLISH_ATTRIBUTION, "comment by letsreview");
  assert.equal(transportLabel("gh"), "gh CLI");
  assert.equal(transportLabel("api"), "GitHub API");
});

test("publish selection omits all-selected ids, keeps subsets in session order, and blocks none", () => {
  assert.deepEqual(selectPublishCommentIds(["a", "b"], ["b", "a"]), { ok: true });
  assert.deepEqual(selectPublishCommentIds(["a", "b", "c"], ["c", "a"]), {
    ok: true,
    commentIds: ["a", "c"],
  });
  assert.deepEqual(selectPublishCommentIds(["a", "b"], []), { ok: false });
  assert.deepEqual(selectPublishCommentIds([], ["a"]), { ok: false });
  assert.equal(publishFormError("123", 1), null);
  assert.equal(publishFormError("123", 0), "Select at least one unresolved comment to publish.");
  assert.match(publishFormError("", 1), /pull request/i);
  assert.deepEqual(buildPublishRequest({ pr: " 123 ", transport: "gh" }), {
    pr: "123",
    transport: "gh",
  });
  assert.deepEqual(
    buildPublishRequest({ pr: "123", transport: "api", commentIds: ["a"] }),
    { pr: "123", transport: "api", commentIds: ["a"] },
  );
  assert.deepEqual(unresolvedFeedbackIds([
    { id: "a", resolved: false },
    { id: "b", resolved: true },
    { id: "c", resolved: false },
  ]), ["a", "c"]);
});

test("requestPublishGitHubComments posts explicit human request and normalizes results/counts", async () => {
  const calls = [];
  const fetchImpl = async (url, init) => {
    calls.push({ url, init });
    return jsonResponse({
      status: "posted",
      transport: "gh",
      pr: { number: 123, url: "https://github.com/acme/widgets/pull/123", owner: "acme", repo: "widgets", fullName: "acme/widgets", headSha: "abc", state: "open" },
      commitId: "abc",
      results: [
        { commentId: "c1", status: "posted", filePath: "src/a.ts", side: "RIGHT", line: 14, startLine: 12, startSide: "RIGHT", githubCommentId: "1", url: "https://github.com/acme/widgets/pull/123#discussion_r1" },
        { commentId: "c2", status: "already_posted", filePath: "src/b.ts", line: 4, url: "https://github.com/acme/widgets/pull/123#discussion_r2" },
      ],
      counts: { posted: 1, alreadyPosted: 1, skipped: 0, failed: 0, inProgress: 0 },
    });
  };
  const response = await requestPublishGitHubComments(
    "proj",
    "sess",
    { pr: "123", commentIds: ["c1", "c2"], transport: "gh" },
    fetchImpl,
  );
  assert.equal(response.status, "posted");
  assert.equal(response.results.length, 2);
  assert.equal(response.counts.alreadyPosted, 1);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].url, "/api/projects/proj/sessions/sess/github/pr-comments");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.headers["Content-Type"], "application/json");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    pr: "123",
    commentIds: ["c1", "c2"],
    transport: "gh",
  });

  // Server counts win; missing counts fall back to computed result counts.
  const computed = await requestPublishGitHubComments("p", "s", { pr: "7", transport: "api" }, async () =>
    jsonResponse({
      status: "partial",
      results: [
        { commentId: "a", status: "posted" },
        { commentId: "b", status: "failed", error: "GitHub rejected the comment" },
      ],
    }),
  );
  assert.deepEqual(computed.counts, {
    posted: 1,
    alreadyPosted: 0,
    skipped: 0,
    failed: 1,
    inProgress: 0,
  });
  assert.equal(canRetryPublish(computed), true);
  assert.match(publishResultSummary(computed), /Published 1 comment; 1 failed\./);
});

test("publish errors preserve status/code/coordinate errors and actionable hints", async () => {
  await assert.rejects(
    () => requestPublishGitHubComments("p", "s", { pr: "123", transport: "gh" }, async () =>
      jsonResponse({
        error: "one or more comments cannot be anchored in the pull request diff",
        code: "invalid_coordinates",
        errors: [
          { commentId: "c1", filePath: "src/a.ts", startLine: 900, endLine: 901, reason: "line_not_in_diff" },
        ],
      }, 422),
    ),
    (err) => {
      assert.ok(err instanceof GitHubPublishApiError);
      assert.equal(err.status, 422);
      assert.equal(err.code, "invalid_coordinates");
      assert.equal(err.coordinateErrors.length, 1);
      assert.equal(
        coordinateErrorLine(err.coordinateErrors[0]),
        "src/a.ts:900–901: Line is not part of the pull request diff.",
      );
      return true;
    },
  );

  await assert.rejects(
    () => requestPublishGitHubComments("p", "s", { pr: "123", transport: "gh" }, async () =>
      jsonResponse({ error: "gh CLI is not installed", code: "transport_unavailable", reason: "gh_not_found" }, 503),
    ),
    (err) => {
      assert.ok(err instanceof GitHubPublishApiError);
      assert.equal(err.reason, "gh_not_found");
      assert.match(publishErrorHint(err), /choose GitHub API/);
      return true;
    },
  );

  await assert.rejects(
    () => requestPublishGitHubComments("p", "s", { pr: "123", transport: "api" }, async () => new Response("bad gateway", { status: 502 })),
    (err) => err instanceof GitHubPublishApiError && err.status === 502 && err.message === "bad gateway",
  );

  await assert.rejects(
    () => requestPublishGitHubComments("p", "s", { pr: "123", transport: "gh" }, async () => new Response("not json", { status: 200 })),
    (err) => err instanceof GitHubPublishApiError && /unreadable publish response/.test(err.message),
  );
});

test("result labels, summaries, retry state and suggestions are human readable", () => {
  assert.equal(publishStatusLabel("posted"), "Published to GitHub");
  assert.equal(publishStatusLabel("up_to_date"), "Already up to date");
  assert.equal(publishStatusLabel("partial"), "Partially published");
  assert.equal(publishStatusLabel("failed"), "Publish failed");
  assert.equal(publishStatusLabel("nothing_to_post"), "Nothing to publish");
  assert.equal(resultStatusLabel("already_posted"), "Already posted");
  assert.equal(resultStatusLabel("in_progress"), "In progress");
  assert.equal(coordinateReasonLabel("range_spans_hunks"), "Range spans more than one hunk.");
  assert.equal(coordinateReasonLabel("file_not_in_pr"), "File is not part of this pull request.");

  assert.equal(publishResultSummary({
    status: "nothing_to_post",
    results: [],
    counts: { posted: 0, alreadyPosted: 0, skipped: 0, failed: 0, inProgress: 0 },
  }), "No unresolved comments were selected to publish.");
  assert.equal(publishResultSummary({
    status: "failed",
    pr: { number: 9, owner: "acme", repo: "widgets", fullName: "acme/widgets" },
    results: [{ commentId: "c", status: "in_progress" }],
    counts: { posted: 0, alreadyPosted: 0, skipped: 0, failed: 0, inProgress: 1 },
  }), "Nothing was published — 1 in progress.");
  assert.equal(canRetryPublish({
    status: "up_to_date",
    results: [{ commentId: "c", status: "already_posted" }],
    counts: { posted: 0, alreadyPosted: 1, skipped: 0, failed: 0, inProgress: 0 },
  }), false);
  assert.equal(suggestedPR({ owner: "local", repo: "widgets", number: 1 }), "");
  assert.equal(suggestedPR({ owner: "acme", repo: "widgets", number: 4 }), "https://github.com/acme/widgets/pull/4");
});
