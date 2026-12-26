import { parseGithubView } from "../src/pages/projects/github-browser-url.ts";
import test from "node:test";
import assert from "node:assert/strict";
import { githubRoute } from "../src/lib/github-route.ts";
import { parseHash } from "../src/types.ts";

test("GitHub paths open projects with PR, stack and filter state intact", () => {
  for (const suffix of ["pulls", "stacks", "pull/42", "pull/42/files"]) {
    const path = `/buyanyautopart/monorepo/${suffix}`;
    const hash = githubRoute(path, "?q=is%3Apr+is%3Aopen&page=2&token=ignore");
    assert.equal(parseHash(hash).name, "projects");
    assert.equal(hash, `#/gh${path}?q=is%3Apr+is%3Aopen&page=2`);
    const remote = new URL(hash.slice(4), "https://github.com");
    assert.equal(remote.pathname,path);
    assert.equal(remote.searchParams.get("q"),"is:pr is:open");
    assert.equal(remote.searchParams.get("page"),"2");
    assert.equal(remote.searchParams.has("token"),false);
  }
  assert.equal(githubRoute("//external.example/owner/repo/pulls",""),null);
  assert.equal(githubRoute("/owner/repo/pull/0",""),null);
});

test("GitHub's Files changed links open the pull request", () => {
  for (const url of [
    "https://github.com/o/r/pull/509/changes",
    "https://github.com/o/r/pull/509/changes/abc1234",
    "https://github.com/o/r/pull/509/commits/abc1234",
  ]) {
    assert.equal(parseGithubView(url)?.number, 509, url);
  }
});
