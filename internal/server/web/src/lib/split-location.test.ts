// @ts-nocheck -- run with `node --test src/lib/split-location.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { splitLocation } from "./split-location.ts";

test("the file name and lines stay apart from the directory", () => {
  assert.deepEqual(splitLocation("a/b/c.go:1–9"), { dir: "a/b/", file: "c.go:1–9" });
  assert.deepEqual(splitLocation("c.go:3"), { dir: "", file: "c.go:3" });
});
