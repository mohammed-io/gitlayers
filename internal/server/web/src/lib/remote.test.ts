// @ts-nocheck -- run with `node --test src/lib/remote.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { isRemoteHost, pollEvery } from "./remote.ts";

test("only a tunnel address counts as a phone link", () => {
  assert.equal(isRemoteHost("calm-blue-link.trycloudflare.com"), true);
  assert.equal(isRemoteHost("my-mac.tail1234.ts.net"), true);
  assert.equal(isRemoteHost("127.0.0.1"), false);
  assert.equal(isRemoteHost("localhost"), false);
  assert.equal(isRemoteHost("trycloudflare.com.example.org"), false);
});

test("a phone polls at most every 10 seconds", () => {
  assert.equal(pollEvery(2000, false), 2000);
  assert.equal(pollEvery(2000, true), 10_000);
  assert.equal(pollEvery(60_000, true), 60_000);
});
