// @ts-nocheck -- run with `node --test src/lib/location.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { appLocation, appPath } from "./location.ts";

const at = (url: string) => {
  const u = new URL(url, "http://x");
  globalThis.window = { location: { pathname: u.pathname, search: u.search, hash: u.hash } };
  return appLocation();
};

test("a path, its query and the line after # make one route", () => {
  assert.equal(at("/project/a/files?file=x.go#L12"), "#/project/a/files?file=x.go#L12");
  assert.equal(appPath(at("/project/a/layers/2#L3")), "/project/a/layers/2#L3");
  assert.equal(at("/"), "");
});

test("an old hash link keeps working", () => {
  assert.equal(at("/#/project/a/overview"), "#/project/a/overview");
});
