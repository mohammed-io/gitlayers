// @ts-nocheck -- run with `node --test src/lib/settings-route.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { OPEN_SETTINGS_EVENT, listenForOpenSettings, withSettings } from "./settings-route.ts";

function withFakeWindow(hash: string, run: (win: { location: { hash: string } }) => void) {
  const win = { location: { hash } };
  const previous = (globalThis as { window?: unknown }).window;
  (globalThis as { window?: unknown }).window = win;
  try {
    run(win);
  } finally {
    (globalThis as { window?: unknown }).window = previous;
  }
}

test("the open-settings event opens the models tab on the current page", () => {
  withFakeWindow("#/project/abc/overview", (win) => {
    const target = new EventTarget();
    listenForOpenSettings(target);
    target.dispatchEvent(new Event(OPEN_SETTINGS_EVENT));
    assert.equal(win.location.hash, "#/project/abc/overview/settings/models");
  });
});

test("the open-settings event on the projects page keeps projects underneath", () => {
  withFakeWindow("#/projects", (win) => {
    const target = new EventTarget();
    listenForOpenSettings(target);
    target.dispatchEvent(new Event(OPEN_SETTINGS_EVENT));
    assert.equal(win.location.hash, "#/projects/settings/models");
  });
});

test("pressing the shortcut twice leaves the same settings route", () => {
  withFakeWindow("#/projects", (win) => {
    const target = new EventTarget();
    listenForOpenSettings(target);
    target.dispatchEvent(new Event(OPEN_SETTINGS_EVENT));
    const once = win.location.hash;
    target.dispatchEvent(new Event(OPEN_SETTINGS_EVENT));
    assert.equal(win.location.hash, once);
  });
});

test("the listener stops once unsubscribed", () => {
  withFakeWindow("#/projects", (win) => {
    const target = new EventTarget();
    const stop = listenForOpenSettings(target);
    stop();
    target.dispatchEvent(new Event(OPEN_SETTINGS_EVENT));
    assert.equal(win.location.hash, "#/projects");
  });
});

test("withSettings keeps the page query under the settings suffix", () => {
  assert.equal(withSettings("#/projects?q=x", "models"), "#/projects/settings/models?q=x");
});
