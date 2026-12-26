// @ts-nocheck -- run with `node --test src/store.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  getUi,
  setFileCollapsed,
  toggleViewed,
  viewedForProject,
} from "./store.ts";
import { summaryKey } from "./lib/seen.ts";

test("viewed flags for the same path do not cross projects", () => {
  toggleViewed("proj-a", "src/main.go");

  assert.equal(viewedForProject(getUi().viewedFiles, "proj-a")["src/main.go"], true);
  assert.deepEqual(viewedForProject(getUi().viewedFiles, "proj-b"), {});
});

test("toggling viewed twice clears the flag for that project only", () => {
  toggleViewed("proj-c", "a.ts");
  toggleViewed("proj-d", "a.ts");
  toggleViewed("proj-c", "a.ts");

  assert.equal(viewedForProject(getUi().viewedFiles, "proj-c")["a.ts"], undefined);
  assert.equal(viewedForProject(getUi().viewedFiles, "proj-d")["a.ts"], true);
});

test("collapsed state is scoped to the project", () => {
  setFileCollapsed("proj-e", "b.ts", true);

  assert.equal(getUi().collapsedFiles["proj-e\u0000b.ts"], true);
  assert.equal(getUi().collapsedFiles["proj-f\u0000b.ts"], undefined);
});

test("seen summary keys differ per project for the same file and index", () => {
  assert.notEqual(summaryKey("proj-a", "x.go", 0), summaryKey("proj-b", "x.go", 0));
});
