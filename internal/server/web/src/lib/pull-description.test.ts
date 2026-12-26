// @ts-nocheck -- run with `node --test src/lib/*.test.ts`
import test from "node:test";
import assert from "node:assert/strict";
import { plainDescription, safeMarkdownHref, toggleTaskAtLine } from "./pull-description.ts";

test("only http, https and mailto links leave the app", () => {
  assert.equal(safeMarkdownHref("https://example.com/a?b=1"), "https://example.com/a?b=1");
  assert.equal(safeMarkdownHref(" http://example.com "), "http://example.com/");
  assert.equal(safeMarkdownHref("mailto:dev@example.com"), "mailto:dev@example.com");

  for (const unsafe of [
    "javascript:alert(1)",
    "JaVaScRiPt:alert(1)",
    "data:text/html,<script>x</script>",
    "vbscript:msgbox",
    "file:///etc/passwd",
    "/relative/path",
    "#fragment",
    "docs/readme.md",
    "https://",
    "https://exa mple.com",
    "https://example.com/\u0000",
    "",
    null,
    undefined,
  ]) {
    assert.equal(safeMarkdownHref(unsafe), null, `expected ${JSON.stringify(unsafe)} to be rejected`);
  }
});

test("toggling a task checks and unchecks only the targeted line", () => {
  const source = ["Intro", "", "- [ ] write tests", "- [x] ship it", "- [ ] docs"].join("\n");
  assert.equal(
    toggleTaskAtLine(source, 3),
    ["Intro", "", "- [x] write tests", "- [x] ship it", "- [ ] docs"].join("\n"),
  );
  assert.equal(
    toggleTaskAtLine(source, 4),
    ["Intro", "", "- [ ] write tests", "- [ ] ship it", "- [ ] docs"].join("\n"),
  );
});

test("toggling keeps the bullet marker, ordered items and CRLF content", () => {
  assert.equal(toggleTaskAtLine("1. [ ] first\n2. [X] second", 1), "1. [x] first\n2. [X] second");
  assert.equal(toggleTaskAtLine("* [ ] star\r\n+ [ ] plus", 2), "* [ ] star\r\n+ [x] plus");
});

test("toggling ignores non-task lines, fenced code, and out-of-range lines", () => {
  const fenced = ["```md", "- [ ] example only", "```", "- [ ] real"].join("\n");
  assert.equal(toggleTaskAtLine(fenced, 2), fenced);
  assert.equal(toggleTaskAtLine(fenced, 4), ["```md", "- [ ] example only", "```", "- [x] real"].join("\n"));

  const prose = "- [ ]not a checkbox\nplain text [ ] here";
  assert.equal(toggleTaskAtLine(prose, 1), prose);
  assert.equal(toggleTaskAtLine(prose, 2), prose);
  assert.equal(toggleTaskAtLine(prose, 0), prose);
  assert.equal(toggleTaskAtLine(prose, 99), prose);
});

test("plain previews collapse markdown and clip to the limit", () => {
  assert.equal(
    plainDescription("## Title\n\nSee [docs](https://x.test) and ![img](https://x.test/a.png)."),
    "Title See docs and img.",
  );
  assert.equal(plainDescription("```js\nconst a = 1\n```"), "[code]");
  assert.equal(plainDescription("abcdefghij", 5), "abcd…");
});
