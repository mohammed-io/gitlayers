// @ts-nocheck
import test from "node:test";
import assert from "node:assert/strict";
import { arrowPoints } from "./screen-arrows.ts";

const first = { left: 0, right: 300, height: 400 };
const next = { left: 440, right: 740, height: 200 };
const button = { x: 90, bottom: 128, rowBottom: 156 };

test("an arrow leaves under its button, along the row gap, into the next screen", () => {
  const points = arrowPoints(first, next, button, { enterY: 56, floor: 400, lane: 0, adjacent: true });
  assert.deepEqual(points, [[90, 128], [90, 161], [312, 161], [312, 56], [440, 56]]);
});

test("every segment turns at right angles", () => {
  const points = arrowPoints(first, next, button, { enterY: 56, floor: 400, lane: 1, adjacent: false });
  points.slice(1).forEach(([x, y], i) => assert.ok(x === points[i][0] || y === points[i][1]));
});

test("a screen further on is reached underneath the others", () => {
  const far = { left: 880, right: 1180, height: 200 };
  const points = arrowPoints(first, far, undefined, { enterY: 56, floor: 400, lane: 0, adjacent: false });
  assert.ok(points.some(([, y]) => y > 400));
  assert.deepEqual(points.at(-1), [880, 56]);
});
