import test from "node:test";
import assert from "node:assert/strict";
import { splitSettings, withSettings } from "../src/lib/settings-route.ts";
import { parseHash } from "../src/types.ts";

test("opening settings keeps the page underneath, including its query", () => {
  for (const page of ["#/projects", "#/project/abc/overview", "#/gh/o/r/pulls?state=closed", "#/gh/o/r/pull/24"]) {
    const url = withSettings(page, "providers");
    assert.match(url, /\/settings\/providers/);
    assert.deepEqual(splitSettings(url), { base: page, tab: "providers" });
    assert.deepEqual(parseHash(url), parseHash(page));
  }
});

test("a bare settings link opens over the projects page", () => {
  assert.deepEqual(splitSettings("#/settings"), { base: "#/projects", tab: "models" });
});
