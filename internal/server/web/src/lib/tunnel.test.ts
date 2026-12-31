// @ts-nocheck -- run with `node --test src/lib/tunnel.test.ts`
import { test } from "node:test";
import assert from "node:assert/strict";
import { registerHooks } from "node:module";

// query.ts pulls in the app; only the pure path builder is under test.
registerHooks({
  resolve: (specifier, context, next) =>
    specifier === "./query" || specifier === "@tanstack/react-query"
      ? { url: "data:text/javascript,export const queryClient={},useQuery=0,useMutation=0", shortCircuit: true }
      : next(specifier, context),
});
const { tunnelPath } = await import("./tunnel.ts");

test("a link is scoped to the project it was asked from", () => {
  assert.equal(tunnelPath("/api/tunnel", ""), "/api/tunnel");
  assert.equal(tunnelPath("/api/tunnel", "abc"), "/api/tunnel?project=abc");
  assert.equal(tunnelPath("/api/tunnel", "abc", "tailscale"), "/api/tunnel?project=abc&provider=tailscale");
});
