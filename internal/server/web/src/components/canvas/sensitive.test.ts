// @ts-nocheck -- run with `node --test src/components/canvas/*.test.ts`
import test from "node:test";
import assert from "node:assert/strict";
import { detectSensitivity } from "./sensitive.ts";

const positive = [
  ["secret", 'const password = process.env.DB_PASSWORD;'],
  ["secret", "headers.Authorization = `Bearer ${apiKey}`;"],
  ["security", "await authorize(user, resource);"],
  ["security", "eval(userInput);"],
  ["security", 'el.innerHTML = html;'],
  ["data", 'await fetch("https://api.example.com/upload", { method: "POST" });'],
  ["data", "axios.post(url, payload);"],
  ["data", "res.send(JSON.stringify(secret));"],
  ["mutation", 'db.Exec("DELETE FROM users WHERE id = ?")'],
  ["mutation", 'db.Exec("UPDATE users SET role = 1 WHERE id = ?")'],
  ["mutation", "fs.writeFileSync(path, data);"],
  ["mutation", "os.remove(path);"],
  ["mutation", "rm -rf /tmp/build"],
];

for (const [kind, line] of positive) {
  test(`flags ${kind}: ${line}`, () => {
    assert.ok(detectSensitivity(line).length > 0);
    assert.ok(detectSensitivity(line).includes(kind));
  });
}

const negative = [
  "const value = 42;",
  "return items.map((item) => item.id);",
  "export function DiffCanvas() {",
  "import { useState } from \"react\";",
  "const total = left + right;",
  "if (count === 0) return null;",
  "// explain the layout for reviewers",
  "const label = \"ordinary text\";",
];

for (const line of negative) {
  test(`leaves ordinary code alone: ${line}`, () => {
    assert.equal(detectSensitivity(line).length, 0);
    assert.deepEqual(detectSensitivity(line), []);
  });
}

test("classification returns each category once", () => {
  const kinds = detectSensitivity('fetch(apiKey, "DELETE FROM sessions")');
  assert.deepEqual([...new Set(kinds)], kinds);
  assert.ok(kinds.includes("secret"));
  assert.ok(kinds.includes("data"));
  assert.ok(kinds.includes("mutation"));
});
