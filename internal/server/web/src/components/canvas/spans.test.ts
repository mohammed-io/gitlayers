// @ts-nocheck -- run with `node --test src/components/canvas/*.test.ts`
import test from "node:test";
import assert from "node:assert/strict";
import { planRowRuns } from "./spans.ts";
import { expandTabs } from "./rows.ts";

// Paint the runs into a character grid, the way the canvas places them.
const paint = (runs, width) => runs.reduce(
  (line, run) => line.slice(0, run.col) + run.text + line.slice(run.col + run.text.length),
  " ".repeat(width),
);

test("highlighted rows keep their tab indentation", () => {
  for (const raw of ["\t}", "\tlog.Printf(\"x\")", "\t\treturn a\t// why"]) {
    const text = expandTabs(raw);
    const at = Math.max(raw.indexOf("Printf"), 1);
    const side = { text: raw, offsets: new Map([[1, [0, raw.length]]]), spans: [{ start: at, end: raw.length, type: "function" }] };
    const runs = planRowRuns({ kind: "add", newNo: 1, oldNo: 0, text }, { new: side, old: side });
    assert.equal(paint(runs, text.length), text);
    assert.ok(runs.every(run => !run.text.includes("\t")));
  }
});
