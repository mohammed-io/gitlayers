// @ts-nocheck -- run with `node --test src/lib/draw-diagrams.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { diagramJob, drawLayerDiagrams } from "./draw-diagrams.ts";

test("reads whether a layer is being drawn", async () => {
  globalThis.fetch = async () => new Response(JSON.stringify({ drawing: true }));
  assert.deepEqual(await diagramJob("p1", 3), { drawing: true });
});

const reply = (status, body) => {
  globalThis.fetch = async (url, init) => {
    assert.equal(url, "/api/projects/p1/change-stack/layers/3/diagrams");
    assert.equal(init.method, "POST");
    return new Response(JSON.stringify(body), { status });
  };
};

test("reports how many diagrams were drawn", async () => {
  reply(200, { count: 2 });
  assert.equal(await drawLayerDiagrams("p1", 3), 2);
});

test("surfaces the server's reason", async () => {
  reply(409, { error: "a review is running" });
  await assert.rejects(drawLayerDiagrams("p1", 3), /a review is running/);
});
