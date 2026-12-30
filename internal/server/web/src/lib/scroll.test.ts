// @ts-nocheck -- run with `node --test src/lib/scroll.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { isScrollKey } from "./scroll.ts";

test("only a scroll key outside a text field counts as scrolling", () => {
  assert.equal(isScrollKey("ArrowDown", { tagName: "DIV" }), true);
  assert.equal(isScrollKey("Enter", { tagName: "DIV" }), false);
  assert.equal(isScrollKey("j", { tagName: "TEXTAREA" }), false);
  assert.equal(isScrollKey(" ", { tagName: "INPUT" }), false);
});
