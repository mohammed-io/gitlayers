import test from "node:test";
import assert from "node:assert/strict";
import {
  loadResume,
  pickAnchor,
  resumeKey,
  saveResume,
} from "./reviewResume.ts";

function memoryStorage() {
  const map = new Map();
  return {
    map,
    getItem: (key) => (map.has(key) ? map.get(key) : null),
    setItem: (key, value) => {
      map.set(key, String(value));
    },
  };
}

test("resume position is stored and loaded per project", () => {
  const storage = memoryStorage();
  saveResume("project-a", { file: "src/a.ts", offset: 120 }, storage);
  saveResume("project-b", { file: "src/b.ts", offset: 4 }, storage);

  const a = loadResume("project-a", storage);
  const b = loadResume("project-b", storage);
  assert.equal(a.file, "src/a.ts");
  assert.equal(a.offset, 120);
  assert.equal(b.file, "src/b.ts");
  assert.equal(b.offset, 4);
  assert.equal(storage.map.size, 2);
  assert.match(resumeKey("project a/b"), /project%20a%2Fb/);
  assert.equal(loadResume("missing", storage), null);
});

test("corrupt or unavailable storage degrades to no resume", () => {
  const storage = memoryStorage();
  storage.setItem(resumeKey("p"), "{not json");
  assert.equal(loadResume("p", storage), null);
  storage.setItem(resumeKey("p"), JSON.stringify({ file: "", offset: 1 }));
  assert.equal(loadResume("p", storage), null);
  storage.setItem(resumeKey("p"), JSON.stringify({ file: "a.ts", offset: "5" }));
  assert.equal(loadResume("p", storage), null);

  assert.doesNotThrow(() =>
    saveResume("p", { file: "a.ts", offset: 10 }, null),
  );
  assert.doesNotThrow(() =>
    saveResume("p", { file: "a.ts", offset: Number.NaN }, storage),
  );
  const throwing = {
    getItem() {
      throw new Error("denied");
    },
    setItem() {
      throw new Error("quota");
    },
  };
  assert.equal(loadResume("p", throwing), null);
  assert.doesNotThrow(() =>
    saveResume("p", { file: "a.ts", offset: 1 }, throwing),
  );
});

test("pickAnchor finds the owning card and preserves the offset within it", () => {
  const cards = [
    { file: "a.ts", top: 0 },
    { file: "b.ts", top: 200 },
    { file: "c.ts", top: 500 },
  ];
  assert.deepEqual(pickAnchor(cards, 0), { file: "a.ts", offset: 0 });
  assert.deepEqual(pickAnchor(cards, 50), { file: "a.ts", offset: 50 });
  assert.deepEqual(pickAnchor(cards, 199), { file: "a.ts", offset: 199 });
  assert.deepEqual(pickAnchor(cards, 200), { file: "b.ts", offset: 0 });
  assert.deepEqual(pickAnchor(cards, 250), { file: "b.ts", offset: 50 });
  assert.deepEqual(pickAnchor(cards, 600), { file: "c.ts", offset: 100 });
  assert.deepEqual(
    pickAnchor([{ file: "only.ts", top: 16 }], 0),
    { file: "only.ts", offset: -16 },
  );
  assert.equal(pickAnchor([], 100), null);
});

test("saved anchor restores to the same scroll offset", () => {
  const storage = memoryStorage();
  const cards = [
    { file: "a.ts", top: 0 },
    { file: "b.ts", top: 300 },
  ];
  const anchor = pickAnchor(cards, 345);
  saveResume("p", anchor, storage);
  const loaded = loadResume("p", storage);

  // Reordered file list still restores exact card + offset.
  const reordered = [
    { file: "b.ts", top: 0 },
    { file: "a.ts", top: 420 },
  ];
  const card = reordered.find((c) => c.file === loaded.file);
  assert.equal(card.top + loaded.offset, 45);
});
