import test from "node:test";
import assert from "node:assert/strict";
import { gesture, cardsFor, explainCard, hunkWindow, matchCards, reviewPosition, resumeQueue, rowKey } from "../src/pages/layer/deck.ts";

test("continue starts on pending work with earlier approvals and rejections reachable", () => {
  const queue = resumeQueue([{path:"pending"}, ...["approve","reject"].map(decision=>({stored:{decision:{decision}}}))]);
  assert.deepEqual(queue.history,["approved","rejected"]);
  assert.equal(queue.cards[queue.history.length].path,"pending");
});

test("browsing earlier decisions preserves the resume position, including at completion", () => {
  assert.deepEqual(reviewPosition(3, 0), {index:0,browsing:true,canGoBack:false});
  assert.equal(reviewPosition(3, 1).browsing,true);
  assert.equal(reviewPosition(3, 3).browsing,false);
  assert.equal(reviewPosition(3, null).index,3);
  assert.equal(reviewPosition(0, null).canGoBack,false);
});
import { detectSensitivity } from "../src/components/canvas/sensitive.ts";
import { parseUnifiedDiff } from "../src/pages/files/parseDiff.ts";
import { buildCanvasRows } from "../src/components/canvas/rows.ts";

test("swipe and full-file canvases keep header-like code and no phantom final line", () => {
  const diff = "--- a/a\n+++ b/a\n@@ -1,2 +1,2 @@\n--- old\n+++ new\n same\n";
  const [card] = cardsFor([{path:"a",diff}]);
  for (const raw of [diff,card.diff]) {
    const rows = buildCanvasRows(parseUnifiedDiff(raw));
    assert.deepEqual(rows.map(r=>r.kind),["del","add","ctx"]);
    assert.equal(rows[2].newNo,2);
    assert.equal(rows[2].oldNo,2);
  }
});

test("subtle mutation emphasis distinguishes writes from comparisons", () => {
  for (const line of ["order.total += fee", "cart[i].quantity = 3", "attempt++", "++n", "value = result"]) {
    assert.ok(detectSensitivity(line).includes("mutation"),line);
  }
  for (const line of ["a === b", "x => x + 1", "const x = 1", "a != b"]) {
    assert.deepEqual(detectSensitivity(line),[]);
  }
});

test("a vertical scroll, diagonal drag or hesitant flick cannot decide a hunk", () => {
  for (const [x,y] of [[12,150],[95,88],[49,0],[-120,100]]) assert.equal(gesture(x,y,360), null);
  assert.equal(gesture(-106,6,360), "rejected");
  assert.equal(gesture(130,-8,390), "approved");
});

test("raw diff cards preserve deletion coordinates and match summaries independently", () => {
  const file = {path:"cart.go",diff:"@@ -2,2 +2 @@\n keep\n-gone\n@@ -22 +21,2 @@\n x\n+y\n",
    hunkSummaries:[{start:22,end:22,severity:"high",text:"Payment"}]};
  const cards=cardsFor([file]);
  assert.equal(cards.length,2);
  assert.equal(cards[0].line,3);
  assert.equal(cards[0].kind,"del");
  assert.equal(cards[1].line,22);
  assert.equal(cards[1].summary.text,"Payment");
  assert.equal(cards[0].summary,undefined);
});

test("prose about security isn't flagged as an executable change", () => {
  const [card] = cardsFor([{path:"guide.md",diff:"@@ -1 +1 @@\n-authorization\n+password\n"}]);
  assert.deepEqual(explainCard(card).checks,[]);
  // No sentence is invented from line counts: that is the Summaries step's job.
  assert.equal(explainCard(card).description,undefined);
});

test("identical hunk headers in sibling files retain separate decisions", () => {
  const cards = cardsFor(["a","b"].map(path=>({path,diff:"@@ -1 +1 @@\n-a\n+b\n"})));
  const mapped = matchCards(cards,[{id:"second",filePath:"b",header:"@@ -1 +1 @@"}]);
  assert.equal(mapped[0].stored,undefined);
  assert.equal(mapped[1].stored.id,"second");
});

function fullHunkDiff(total, changedLines) {
  const rows = [`@@ -1,${total} +1,${total} @@`];
  for (let n = 1; n <= total; n++) {
    if (changedLines.has(n)) {
      rows.push(`-line ${n} old`);
      rows.push(`+line ${n} new`);
    } else rows.push(` line ${n}`);
  }
  return rows.join("\n") + "\n";
}

function threeLineHunkDiff(line, total) {
  const start = Math.max(1, line - 3);
  const end = Math.min(total, line + 3);
  const count = end - start + 1;
  const rows = [`@@ -${start},${count} +${start},${count} @@`];
  for (let n = start; n <= end; n++) {
    if (n === line) rows.push(`-line ${n} old`, `+line ${n} new`);
    else rows.push(` line ${n}`);
  }
  return rows.join("\n") + "\n";
}

test("swipe window keeps about 8 context lines and marks only the card's rows", () => {
  const card = { diff: threeLineHunkDiff(20, 40) };
  const wide = fullHunkDiff(40, new Set([20, 25]));
  const window = hunkWindow(card, wide);
  const sections = parseUnifiedDiff(window.diff);
  assert.ok(sections.length > 0 && sections.every((s) => s.type === "rows"), "window must not show unmodified-lines bars");
  const rows = sections.flatMap((s) => s.rows);
  assert.equal(rows[0].type, "ctx");
  assert.equal(rows[0].oldNo, 12);
  assert.equal(rows.at(-1).oldNo, 27);
  // The neighbouring hunk's change is dimmed (outside the card's own rows).
  assert.ok(rows.some((r) => r.type === "add" && r.newNo === 25));
  assert.ok(window.cardRows.has(rowKey(20, 0)));
  assert.ok(window.cardRows.has(rowKey(0, 20)));
  assert.ok(window.cardRows.has(rowKey(17, 17)));
  assert.ok(!window.cardRows.has(rowKey(25, 0)));
  assert.ok(!window.cardRows.has(rowKey(0, 25)));
  assert.ok(!window.cardRows.has(rowKey(12, 12)));
});

test("swipe window has no collapsed bars when only surrounding context is wide", () => {
  const card = { diff: threeLineHunkDiff(20, 40) };
  const window = hunkWindow(card, fullHunkDiff(40, new Set([20])));
  const sections = parseUnifiedDiff(window.diff);
  assert.ok(sections.every((s) => s.type === "rows"));
  const rows = sections.flatMap((s) => s.rows);
  assert.equal(rows[0].oldNo, 12);
  assert.equal(rows.at(-1).oldNo, 28);
});

test("swipe window falls back to the original hunk when wide context is missing or moved", () => {
  const card = { diff: threeLineHunkDiff(20, 40) };
  for (const wide of [null, "", fullHunkDiff(40, new Set([21]))]) {
    const window = hunkWindow(card, wide);
    assert.equal(window.diff, card.diff);
    assert.ok(window.cardRows.has(rowKey(17, 17)));
    assert.ok(window.cardRows.has(rowKey(0, 20)));
  }
});
