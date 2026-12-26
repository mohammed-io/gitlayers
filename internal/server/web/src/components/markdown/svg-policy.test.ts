// @ts-nocheck -- run with `node --test src/components/markdown/*.test.ts`
import test from "node:test";
import assert from "node:assert/strict";
import { hasExternalUrlRef, isSafeSvgHref, stripExternalCssRefs } from "./svg-policy.ts";

test("svg hrefs survive only as same-document fragments", () => {
  assert.equal(isSafeSvgHref("#node-a"), true);
  for (const href of ["https://evil.test/track.png", "//evil.test/x", "javascript:alert(1)", "node-a"]) {
    assert.equal(isSafeSvgHref(href), false, href);
  }
});

test("url() and @import references must stay inside the document", () => {
  assert.equal(hasExternalUrlRef("url(#grad)"), false);
  assert.equal(hasExternalUrlRef("fill: url('#grad')"), false);
  assert.equal(hasExternalUrlRef("filter: url(https://evil.test/f.svg#x)"), true);
  assert.equal(hasExternalUrlRef('fill="url(//evil.test/p)"'), true);
  assert.equal(hasExternalUrlRef("@import url(https://fonts.test/a.css);"), true);
});

test("external CSS references are neutralised while local ones are kept", () => {
  const css = [
    "@import url(https://fonts.test/a.css);",
    ".node { fill: url(#grad); background: url(https://evil.test/bg.png); }",
  ].join("\n");
  const cleaned = stripExternalCssRefs(css);
  assert.equal(cleaned.includes("https://"), false);
  assert.equal(cleaned.includes("@import"), false);
  assert.ok(cleaned.includes("url(#grad)"));
});
