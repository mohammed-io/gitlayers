import test from "node:test";
import assert from "node:assert/strict";
import {
  SHORTCUTS,
  filterShortcuts,
  isMacPlatform,
  keyLabel,
  shortcutById,
} from "../src/lib/shortcuts.ts";
import { reduceHold, type HoldEvent, type HoldState } from "../src/lib/modifier-hold.ts";

const down = (key: string, repeat = false): HoldEvent => ({ type: "keydown", key, repeat });
const up = (key: string): HoldEvent => ({ type: "keyup", key });

/** Folds events through the reducer, returning the final state and every effect. */
function run(events: HoldEvent[], start: HoldState = "idle") {
  const effects: string[] = [];
  const state = events.reduce((current, event) => {
    const step = reduceHold(current, event);
    if (step.effect) effects.push(step.effect);
    return step.state;
  }, start);
  return { state, effects };
}

test("a lone Cmd or Ctrl hold arms the timer and opens the sheet on timeout", () => {
  const held = run([down("Meta")]);
  assert.equal(held.state, "pending");
  assert.deepEqual(held.effects, ["arm"]);

  const opened = run([down("Meta"), { type: "timeout" }]);
  assert.equal(opened.state, "fired");
  assert.deepEqual(opened.effects, ["arm", "open"]);

  assert.deepEqual(run([down("Control"), { type: "timeout" }]).effects, ["arm", "open"]);
});

test("releasing before the timeout cancels without opening", () => {
  const released = run([down("Meta"), up("Meta"), { type: "timeout" }]);
  assert.equal(released.state, "idle");
  assert.deepEqual(released.effects, ["arm", "cancel"]);
});

test("a chord key pressed during the hold never opens the sheet", () => {
  const chord = run([down("Meta"), down("k"), { type: "timeout" }, up("Meta")]);
  assert.equal(chord.state, "idle");
  assert.deepEqual(chord.effects, ["arm", "cancel"]);
});

test("Cmd+Ctrl together and pointer presses during the hold are chords", () => {
  assert.deepEqual(run([down("Meta"), down("Control"), { type: "timeout" }]).effects, [
    "arm",
    "cancel",
  ]);
  assert.deepEqual(run([down("Meta"), { type: "pointerdown" }, { type: "timeout" }]).effects, [
    "arm",
    "cancel",
  ]);
});

test("auto-repeat of the modifier does not restart the hold", () => {
  const repeated = run([down("Meta"), down("Meta", true), { type: "timeout" }]);
  assert.equal(repeated.state, "fired");
  assert.deepEqual(repeated.effects, ["arm", "open"]);
});

test("a fresh hold after a chord arms again", () => {
  const next = run([down("Meta"), down("k"), up("k"), up("Meta"), down("Meta")]);
  assert.equal(next.state, "pending");
  assert.deepEqual(next.effects, ["arm", "cancel", "arm"]);
});

test("the sheet stays open after release, and typing while it is open does nothing", () => {
  const open = run([down("Meta"), { type: "timeout" }, down("a"), up("Meta")]);
  assert.equal(open.state, "idle");
  assert.deepEqual(open.effects, ["arm", "open"]);
});

test("blur resets a pending hold without opening", () => {
  const blurred = run([down("Meta"), { type: "blur" }, { type: "timeout" }]);
  assert.equal(blurred.state, "idle");
  assert.deepEqual(blurred.effects, ["arm", "cancel"]);
});

test("filterShortcuts matches every query token across label, group and keys", () => {
  const ids = (query: string) => filterShortcuts(SHORTCUTS, query).map((s) => s.id);

  assert.equal(filterShortcuts(SHORTCUTS, "  ").length, SHORTCUTS.length);
  assert.deepEqual(ids("approve"), ["swipe.approve"]);
  assert.deepEqual(ids("cmd k"), ["search"]);
  assert.deepEqual(ids("ctrl enter"), ["composer.save"]);
  assert.deepEqual(ids("files collapse"), ["files.collapse"]);
  assert.deepEqual(ids("zzz-no-such-shortcut"), []);
});

test("mod renders as Cmd on Apple platforms and Ctrl elsewhere", () => {
  assert.equal(keyLabel("mod", true), "⌘");
  assert.equal(keyLabel("mod", false), "Ctrl");
  assert.equal(keyLabel("Enter", true), "⏎");
  assert.equal(isMacPlatform("MacIntel"), true);
  assert.equal(isMacPlatform("Win32"), false);
  assert.deepEqual(shortcutById("swipe.approve").keys, ["A"]);
});
