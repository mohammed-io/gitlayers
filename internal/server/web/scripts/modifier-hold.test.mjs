import test from "node:test";
import assert from "node:assert/strict";
import { installModifierHold } from "../src/lib/modifier-hold.ts";

function hold(focused, keys = {}) {
  const win = Object.assign(new EventTarget(), {
    setTimeout,
    clearTimeout,
    document: Object.assign(new EventTarget(), {
      hasFocus: () => focused,
      visibilityState: "visible",
    }),
  });
  return new Promise((done) => {
    let opened = 0;
    const stop = installModifierHold(win, () => opened++, 5);
    win.dispatchEvent(Object.assign(new Event("keydown"), { key: "Meta", repeat: false, ...keys }));
    setTimeout(() => {
      stop();
      done(opened);
    }, 20);
  });
}

test("holding Cmd opens shortcuts only in a focused window", async () => {
  assert.equal(await hold(true), 1);
  assert.equal(await hold(false), 0);
});

test("Cmd pressed with Shift, as for a screenshot, opens nothing", async () => {
  assert.equal(await hold(true, { shiftKey: true }), 0);
});
