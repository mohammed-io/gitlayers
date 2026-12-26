import test from "node:test";
import assert from "node:assert/strict";
import {
  githubHashFor,
  githubHashForView,
  githubParamFromHash,
  githubViewFromHash,
  githubViewUrl,
  hasActiveFilters,
  PAGE_SIZE,
  parseGithubView,
  pullsViewFor,
  resolveBodyFor,
  resolveUrlFor,
  viewInputText,
  viewWithTab,
  withViewChanges,
} from "../src/pages/projects/github-browser-url.ts";
import {
  commitDisplays,
  countLabel,
  filterInferredChains,
  filterPullRequests,
  filterStacks,
  findInferredChain,
  initials,
  inferredChainNumbers,
  membershipLabel,
  pullState,
  relativeTime,
  shortSha,
  sortPulls,
  stackPositionLabel,
} from "../src/pages/projects/github-browser-model.ts";
import { pullErrorMessage, PullApiError } from "../src/pages/projects/github-browser-api.ts";

function pr(over = {}) {
  return {
    number: 42,
    title: "Add passkey sign in",
    state: "open",
    draft: false,
    merged: false,
    url: "https://github.com/acme/widgets/pull/42",
    author: "alice",
    baseRef: "main",
    headRef: "feat/passkeys",
    crossFork: false,
    createdAt: "2026-12-20T10:00:00Z",
    updatedAt: "2026-12-24T10:00:00Z",
    ...over,
  };
}

const entry = (over = {}) => ({
  position: 1,
  number: 1,
  title: "Base work",
  state: "open",
  draft: false,
  author: "alice",
  headRef: "feat/base",
  ...over,
});

test("parseGithubView accepts repo, pulls, stacks and PR paths", () => {
  const repo = parseGithubView("acme/widgets");
  assert.equal(repo?.kind, "pulls");
  assert.equal(repo?.tab, "pulls");
  assert.equal(repo?.repo, "acme/widgets");
  assert.equal(repo?.state, "open");
  assert.equal(repo?.page, 1);
  assert.equal(githubViewUrl(repo), "https://github.com/acme/widgets/pulls");

  const pulls = parseGithubView(
    "https://github.com/acme/widgets/pulls/?q=is%3Aopen+author%3Aalice&state=closed&page=3&sort=updated&direction=asc&base=main&head=feat%2Fx",
  );
  assert.equal(pulls?.kind, "pulls");
  assert.equal(pulls?.q, "is:open author:alice");
  assert.equal(pulls?.state, "closed");
  assert.equal(pulls?.page, 3);
  assert.equal(pulls?.sort, "updated");
  assert.equal(pulls?.direction, "asc");
  assert.equal(pulls?.base, "main");
  assert.equal(pulls?.head, "feat/x");
  assert.equal(
    githubViewUrl(pulls),
    "https://github.com/acme/widgets/pulls?state=closed&q=is%3Aopen+author%3Aalice&page=3&sort=updated&direction=asc&base=main&head=feat%2Fx",
  );

  const stacks = parseGithubView("github.com/acme/widgets/stacks");
  assert.equal(stacks?.kind, "stacks");
  assert.equal(stacks?.tab, "stacks");
  assert.equal(parseGithubView("/acme/widgets/pulls")?.repo, "acme/widgets");

  const stackDetail = parseGithubView("acme/widgets/stacks/17");
  assert.equal(stackDetail?.kind, "stacks");
  assert.equal(stackDetail?.stackId, "17");
  // The API resolves /stacks only; the id stays for UI selection.
  assert.equal(resolveUrlFor(stackDetail), "https://github.com/acme/widgets/stacks");

  const pull = parseGithubView("acme/widgets/pull/123/files?w=1");
  assert.equal(pull?.kind, "pull");
  assert.equal(pull?.number, 123);
  assert.equal(pull?.tab, "pulls");
  assert.equal(githubViewUrl(pull), "https://github.com/acme/widgets/pull/123");
  assert.equal(viewInputText(pull), "acme/widgets/pull/123");
});

test("parseGithubView rejects other hosts, traversal and malformed paths", () => {
  const bad = [
    "",
    "   ",
    "acme",
    "gitlab.com/acme/widgets/pulls",
    "https://gitlab.com/acme/widgets/pulls",
    "https://github.com.evil.test/acme/widgets/pulls",
    "https://github.com/acme/widgets/issues",
    "https://github.com/acme/widgets/pull/abc",
    "https://github.com/acme/widgets/pull/0",
    "https://github.com/acme/widgets/pull",
    "https://github.com/acme/widgets/pull/12/unknown",
    "https://github.com/acme/widgets/pulls/extra",
    "https://github.com/acme/widgets/stacks/1/extra",
    "https://github.com/acme/..",
    "https://github.com/../widgets/pulls",
    "acme/widgets.git/pulls",
    "https://github.com/acme/%2e%2e/pulls",
  ];
  for (const input of bad) {
    assert.equal(parseGithubView(input), null, input);
  }
});

test("hash helpers round-trip the github param and keep native query data", () => {
  const view = parseGithubView(
    "https://github.com/acme/widgets/pulls?q=is%3Aopen&state=all&page=2",
  );
  const hash = githubHashForView(view);
  assert.ok(hash.startsWith("#/gh/acme/widgets/pulls?"));
  assert.equal(githubViewFromHash("#/gh/buyanyautopart/monorepo/stacks")?.kind, "stacks");
  const param = githubParamFromHash(hash);
  assert.equal(param, githubViewUrl(view));
  const back = githubViewFromHash(hash);
  assert.equal(back?.repo, "acme/widgets");
  assert.equal(back?.q, "is:open");
  assert.equal(back?.state, "all");
  assert.equal(back?.page, 2);

  assert.equal(githubParamFromHash("#/projects"), null);
  assert.equal(githubParamFromHash("#/project/abc/overview?github=x"), null);
  assert.equal(githubParamFromHash("#/projects?github="), null);
  assert.equal(githubViewFromHash("#/projects?github=not-a-url"), null);
  assert.equal(
    githubHashFor("https://github.com/acme/widgets/pulls"),
    "#/gh/acme/widgets/pulls",
  );
});

test("resolve request bodies follow PULLS-API.md", () => {
  const pulls = parseGithubView("acme/widgets/pulls?state=closed&page=2");
  assert.deepEqual(resolveBodyFor(pulls), {
    url: "https://github.com/acme/widgets/pulls",
    state: "closed",
    page: 2,
    perPage: PAGE_SIZE,
  });
  const stacks = parseGithubView("acme/widgets/stacks/9");
  assert.deepEqual(resolveBodyFor(stacks), {
    url: "https://github.com/acme/widgets/stacks",
    state: "open",
    page: 1,
    perPage: PAGE_SIZE,
  });
  const pull = parseGithubView("acme/widgets/pull/7/commits");
  assert.deepEqual(resolveBodyFor(pull), {
    url: "https://github.com/acme/widgets/pull/7",
  });
});

test("tab and filter transitions keep query state and reset page appropriately", () => {
  const list = parseGithubView(
    "acme/widgets/pulls?q=is%3Aopen&state=closed&page=3&sort=updated&direction=asc",
  );
  const toStacks = viewWithTab(list, "stacks");
  assert.equal(toStacks.kind, "stacks");
  assert.equal(toStacks.tab, "stacks");
  assert.equal(toStacks.q, "is:open");
  assert.equal(toStacks.state, "closed");
  assert.equal(toStacks.page, 1);

  const preview = parseGithubView("acme/widgets/pull/42");
  const backToList = viewWithTab(preview, "pulls");
  assert.equal(backToList.kind, "pulls");
  assert.equal(backToList.number, undefined);
  assert.equal(backToList.tab, "pulls");

  const backToStacks = viewWithTab(preview, "stacks");
  assert.equal(backToStacks.kind, "stacks");
  assert.equal(backToStacks.number, undefined);

  const fromStacks = pullsViewFor(list);
  assert.equal(fromStacks.kind, "pulls");
  assert.equal(fromStacks.q, "is:open");
  assert.equal(fromStacks.page, 3);
  assert.equal(pullsViewFor(toStacks).tab, "pulls");

  const filtered = withViewChanges(list, { q: "author:alice" });
  assert.equal(filtered.page, 1);
  assert.equal(filtered.state, "closed");
  assert.equal(withViewChanges(list, { page: 4 }).page, 4);
  assert.equal(withViewChanges(list, { state: "all" }).page, 1);
  assert.equal(hasActiveFilters(list), true);
  assert.equal(hasActiveFilters(parseGithubView("acme/widgets/pulls")), false);
});

test("filterPullRequests applies state, q qualifiers, branch filters and sort", () => {
  const pulls = [
    pr({ number: 1, title: "Fix login crash", author: "alice", headRef: "fix/login" }),
    pr({
      number: 2,
      title: "Draft payments work",
      draft: true,
      author: "bob",
      headRef: "feat/pay",
      createdAt: "2026-12-22T10:00:00Z",
      updatedAt: "2026-12-23T10:00:00Z",
    }),
    pr({ number: 3, title: "Old merged branch", state: "closed", merged: true, author: "carol" }),
    pr({ number: 4, title: "WIP: passkey flow", draft: true, author: "alice", baseRef: "release" }),
  ];
  const base = { state: "open", q: "" };
  assert.deepEqual(filterPullRequests(pulls, base).pulls.map((p) => p.number), [1, 2, 4]);
  assert.deepEqual(
    filterPullRequests(pulls, { ...base, state: "closed" }).pulls.map((p) => p.number),
    [3],
  );
  assert.deepEqual(
    filterPullRequests(pulls, { ...base, state: "all" }).pulls.map((p) => p.number),
    [1, 2, 3, 4],
  );
  assert.deepEqual(
    filterPullRequests(pulls, { ...base, q: "author:alice" }).pulls.map((p) => p.number),
    [1, 4],
  );
  assert.deepEqual(
    filterPullRequests(pulls, { ...base, q: "author:alice is:draft" }).pulls.map((p) => p.number),
    [4],
  );
  assert.deepEqual(
    filterPullRequests(pulls, { ...base, q: "-author:alice" }).pulls.map((p) => p.number),
    [2],
  );
  assert.deepEqual(
    filterPullRequests(pulls, { ...base, q: "is:merged", state: "all" }).pulls.map((p) => p.number),
    [3],
  );
  assert.deepEqual(
    filterPullRequests(pulls, { ...base, q: "base:release" }).pulls.map((p) => p.number),
    [4],
  );
  assert.deepEqual(
    filterPullRequests(pulls, { ...base, q: "passkey" }).pulls.map((p) => p.number),
    [4],
  );
  assert.deepEqual(
    filterPullRequests(pulls, { ...base, q: "#42", state: "all" }).pulls.map((p) => p.number),
    [],
  );
  assert.deepEqual(
    filterPullRequests(pulls, { ...base, base: "release" }).pulls.map((p) => p.number),
    [4],
  );
  assert.deepEqual(
    filterPullRequests(pulls, { ...base, head: "feat/pay" }).pulls.map((p) => p.number),
    [2],
  );
  assert.equal(filterPullRequests(pulls, { ...base, q: "nomatch" }).total, 4);

  const byUpdated = sortPulls(pulls.slice(0, 2), "updated", "asc").map((p) => p.number);
  assert.deepEqual(byUpdated, [2, 1]);
  const byCreated = sortPulls(pulls.slice(0, 2), "created", "desc").map((p) => p.number);
  assert.deepEqual(byCreated, [2, 1]);
  assert.deepEqual(sortPulls(pulls, undefined, "asc"), pulls);
});

test("stack filters preserve stacks and mark inferred chains distinctly", () => {
  const stacks = [
    {
      kind: "github_stack",
      source: "github",
      number: 5,
      baseRef: "main",
      open: true,
      pullRequests: [
        entry({ position: 1, number: 10, title: "API foundations", headRef: "feat/api" }),
        entry({ position: 2, number: 11, title: "API client", headRef: "feat/client", author: "bob" }),
      ],
    },
    {
      kind: "github_stack",
      source: "github",
      number: 6,
      baseRef: "main",
      open: true,
      pullRequests: [entry({ position: 1, number: 20, title: "Docs refresh", author: "carol" })],
    },
  ];
  assert.equal(filterStacks(stacks, "").length, 2);
  const byEntry = filterStacks(stacks, "client");
  assert.equal(byEntry.length, 1);
  assert.deepEqual(byEntry[0].pullRequests.map((e) => e.number), [11]);
  const byStack = filterStacks(stacks, "stack #6");
  assert.deepEqual(byStack.map((s) => s.number), [6]);
  assert.equal(filterStacks(stacks, "zzz").length, 0);

  const chains = [
    {
      kind: "inferred_chain",
      source: "inferred",
      confirmed: false,
      reason: "Inferred from branch refs",
      baseRef: "main",
      pullRequests: [
        entry({ position: 1, number: 30, title: "Auth base", author: "alice" }),
        entry({ position: 2, number: 31, title: "Auth UI", author: "dave" }),
      ],
    },
  ];
  assert.equal(filterInferredChains(chains, "").length, 1);
  assert.deepEqual(
    filterInferredChains(chains, "dave")[0].pullRequests.map((e) => e.number),
    [31],
  );
  assert.equal(filterInferredChains(chains, "nobody").length, 0);

  const inferred = inferredChainNumbers(chains);
  assert.equal(inferred.has(31), true);
  assert.equal(inferred.has(10), false);
  const match = findInferredChain(chains, 31);
  assert.equal(match?.index, 1);
  assert.equal(match?.length, 2);
  assert.equal(findInferredChain(chains, 99), null);

  assert.equal(stackPositionLabel(stacks[0], 11), "Stack #5 · 2 of 2");
  assert.equal(stackPositionLabel(stacks[0], 99), "Stack #5");
  assert.equal(membershipLabel({ status: "github_stack", position: 1, size: 3 }), "GitHub stack · 1 of 3");
  assert.equal(membershipLabel({ status: "not_in_stack" }), "Not in a GitHub stack");
  assert.equal(membershipLabel({ status: "unsupported" }), "Stack metadata unsupported");
});

test("PR state, commits and relative time format without relying on color", () => {
  assert.deepEqual(pullState({ state: "open" }), { label: "Open", kind: "open" });
  assert.deepEqual(pullState({ state: "open", draft: true }), { label: "Draft", kind: "draft" });
  assert.deepEqual(pullState({ state: "closed", merged: true }), { label: "Merged", kind: "merged" });
  assert.deepEqual(pullState({ state: "closed" }), { label: "Closed", kind: "closed" });

  const commits = commitDisplays([
    {
      sha: "9f1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c",
      message: "Add passkey challenge\n\nVerify challenge before session.",
      authorName: "Alice",
      authoredAt: "2026-12-24T10:00:00Z",
      url: "https://github.com/acme/widgets/commit/9f1c2d3",
    },
    { sha: "abcdef123456", message: "Single line", authorLogin: "bob" },
  ]);
  assert.equal(commits[0].headline, "Add passkey challenge");
  assert.equal(commits[0].body, "Verify challenge before session.");
  assert.equal(commits[0].author, "Alice");
  assert.equal(commits[0].date, "2026-12-24T10:00:00Z");
  assert.equal(commits[1].headline, "Single line");
  assert.equal(commits[1].body, "");
  assert.equal(commits[1].author, "bob");
  assert.equal(shortSha(commits[0].sha), "9f1c2d3");

  const now = new Date("2026-12-24T12:00:00Z").getTime();
  assert.equal(relativeTime("2026-12-24T11:59:40Z", now), "just now");
  assert.equal(relativeTime("2026-12-24T11:55:00Z", now), "5m ago");
  assert.equal(relativeTime("2026-12-24T09:00:00Z", now), "3h ago");
  assert.equal(relativeTime("2026-12-22T12:00:00Z", now), "2d ago");
  assert.equal(relativeTime("2026-10-24T12:00:00Z", now), "2mo ago");
  assert.equal(relativeTime("2025-12-01T12:00:00Z", now), "1y ago");
  assert.equal(relativeTime(undefined, now), "");
  assert.equal(relativeTime("not-a-date", now), "");

  assert.equal(initials("alice"), "AL");
  assert.equal(initials("Alice Smith"), "AS");
  assert.equal(initials(""), "?");
  assert.equal(countLabel(1, "commit"), "1 commit");
  assert.equal(countLabel(3, "commit"), "3 commits");
});

test("pull errors map auth and rate limit to actionable copy", () => {
  assert.match(pullErrorMessage(new PullApiError(401, {})), /gh auth login/);
  assert.match(pullErrorMessage(new PullApiError(403, {})), /permissions/);
  assert.match(pullErrorMessage(new PullApiError(429, {})), /rate limit/i);
  assert.equal(
    pullErrorMessage(new PullApiError(502, { error: "GitHub unreachable" })),
    "GitHub unreachable",
  );
  assert.equal(pullErrorMessage(new Error("offline")), "offline");
});
