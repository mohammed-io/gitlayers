// @ts-nocheck -- run with `node --test src/lib/project-path.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { parseHash, routeToHash } from "../types.ts";

test("readable project paths round-trip", () => {
  for (const projectID of [
    "gh/acme/api",
    "gh/acme/api/tree/feature/files",
    "gh/acme/api/pulls/332",
    "gl/group/sub/repo",
    "local/my.app~2",
  ]) {
    assert.deepEqual(parseHash(routeToHash({ name: "comments", projectID })), { name: "comments", projectID });
    assert.deepEqual(parseHash(`#/${projectID}/layers/2`), {
      name: "layer", layerId: 2, fileIndex: undefined, line: undefined, projectID,
    });
  }
});

test("a pull request path with no page opens its overview", () => {
  assert.deepEqual(parseHash("#/gh/acme/api/pulls/332"), { name: "overview", projectID: "gh/acme/api/pulls/332" });
});

test("GitHub browser paths are not projects", () => {
  for (const hash of ["#/gh/acme/api/pulls", "#/gh/acme/api/pull/3", "#/gh/acme/api/pulls?page=2"]) {
    assert.deepEqual(parseHash(hash), { name: "projects" });
  }
});

test("hashed project links still work", () => {
  assert.deepEqual(parseHash("#/project/abc/history"), { name: "history", projectID: "abc" });
  assert.equal(routeToHash({ name: "history", projectID: "abc" }), "#/project/abc/history");
});
