import test from "node:test";
import assert from "node:assert/strict";
import {
  IMPACT_COLOR,
  IMPACT_LABEL,
  IMPACT_ORDER,
  computeHighlight,
  edgeHandles,
  edgeId,
  filterBlastNodes,
  impactCounts,
  impactLabel,
  layoutBlastGraph,
  neighborEdges,
  nodeColumn,
  nodeHeight,
  nodeImpact,
  nodeWidth,
  overallRisk,
  rankBlastNodes,
  visibleBlastEdges,
} from "../src/pages/blast/graph.ts";

function layer(over = {}) {
  return { id: "l1", kind: "layer", title: "Layer one", x: 0, y: 0, ...over };
}

function file(id, impact, over = {}) {
  return { id, kind: "file", title: id, impact, filePath: `src/${id}.ts`, x: 0, y: 0, ...over };
}

const edge = (from, to, kind = "changed") => ({ from, to, kind });

test("impact vocabulary is explicit, labeled and color-coded without relying on color alone", () => {
  assert.deepEqual([...IMPACT_ORDER], ["upstream", "changed", "downstream", "impacted"]);
  assert.equal(impactLabel(undefined), "Changed");
  assert.equal(impactLabel("upstream"), "Upstream");
  assert.equal(impactLabel("downstream"), "Downstream");
  assert.equal(impactLabel("impacted"), "Potentially impacted");
  assert.equal(impactLabel("unexpected"), "Changed");
  for (const kind of IMPACT_ORDER) {
    assert.ok(IMPACT_LABEL[kind].length > 0);
    assert.match(IMPACT_COLOR[kind], /^#[0-9a-f]{6}$/);
  }
  const colors = new Set(IMPACT_ORDER.map((kind) => IMPACT_COLOR[kind]));
  assert.equal(colors.size, IMPACT_ORDER.length);
  assert.equal(new Set(IMPACT_ORDER.map((kind) => IMPACT_LABEL[kind])).size, IMPACT_ORDER.length);
});

test("layers always sit in changed; files follow their impact", () => {
  assert.equal(nodeImpact(layer()), "changed");
  assert.equal(nodeImpact(layer({ impact: "upstream" })), "upstream");
  assert.equal(nodeColumn(layer({ impact: "upstream" })), "changed");
  assert.equal(nodeColumn(file("u", "upstream")), "upstream");
  assert.equal(nodeColumn(file("d", "downstream")), "downstream");
  assert.equal(nodeColumn(file("i", "impacted")), "impacted");
  assert.equal(nodeColumn(file("x", undefined)), "changed");
  assert.equal(nodeColumn(file("x", "nonsense")), "changed");
});

test("overall risk names the worst signal with a readable label and tone", () => {
  const concern = (severity) => ({ id: "F1", severity, title: "", detail: "", status: "Observed", files: [], layerId: 1, evidence: [] });
  assert.deepEqual(overallRisk([concern("Critical")], []), { label: "Critical risk", tone: "red" });
  assert.deepEqual(overallRisk([concern("High")], []), { label: "High risk", tone: "red" });
  assert.deepEqual(overallRisk([], [file("i", "impacted")]), { label: "Medium risk", tone: "orange" });
  assert.deepEqual(overallRisk([concern("High")], [file("i", "impacted")]), { label: "High risk", tone: "red" });
  assert.deepEqual(overallRisk([concern("Low")], [layer()]), { label: "Low risk", tone: "yellow" });
  assert.deepEqual(overallRisk([], [layer()]), { label: "Low risk", tone: "yellow" });
  assert.deepEqual(overallRisk([], []), { label: "No signal", tone: "green" });
});

test("ranking prioritizes linked findings, then dependents and impact, without mutating input", () => {
  const quiet = layer({ id: "quiet", lines: 5000, dependents: 0, security: [] });
  const findings = layer({ id: "findings", lines: 20, dependents: 1, security: ["F1"] });
  const deps = layer({ id: "deps", lines: 20, dependents: 8, security: [] });
  const impacted = file("i", "impacted", { lines: 10 });
  const input = [quiet, impacted, deps, findings];
  const ranked = rankBlastNodes(input);
  assert.deepEqual(ranked.map((node) => node.id), ["findings", "deps", "quiet", "i"]);
  assert.deepEqual(input.map((node) => node.id), ["quiet", "i", "deps", "findings"], "input stays untouched");
});

test("impact counts follow the visible node columns", () => {
  const counts = impactCounts([
    layer({ id: "l1" }),
    layer({ id: "l2" }),
    file("u1", "upstream"),
    file("i1", "impacted"),
    file("i2", "impacted"),
  ]);
  assert.deepEqual(counts, { changed: 2, upstream: 1, downstream: 0, impacted: 2 });
});

test("filters combine impact kinds with all-token search across titles, paths, tags and finding ids", () => {
  const nodes = [
    layer({ id: "l1", title: "Share videos through a watch page", security: ["F6"], tags: ["PUBLIC API"] }),
    file("f1", "impacted", { title: "share-links.ts", filePath: "src/server/routes/share-links.ts" }),
    file("f2", "upstream", { title: "index.ts", filePath: "src/index.ts" }),
  ];
  const all = new Set(IMPACT_ORDER);
  assert.deepEqual(filterBlastNodes(nodes, all, "").map((n) => n.id), ["l1", "f1", "f2"]);
  assert.deepEqual(filterBlastNodes(nodes, new Set(["upstream"]), "").map((n) => n.id), ["f2"]);
  assert.deepEqual(filterBlastNodes(nodes, all, "share").map((n) => n.id), ["l1", "f1"]);
  assert.deepEqual(filterBlastNodes(nodes, all, "server share").map((n) => n.id), ["f1"]);
  assert.deepEqual(filterBlastNodes(nodes, all, "f6").map((n) => n.id), ["l1"]);
  assert.deepEqual(filterBlastNodes(nodes, all, "public api").map((n) => n.id), ["l1"]);
  assert.deepEqual(filterBlastNodes(nodes, all, "missing"), []);
  assert.deepEqual(filterBlastNodes(nodes, new Set(), ""), []);
});

test("edges survive filters only when both endpoints are visible, keeping original ids", () => {
  const edges = [edge("a", "b"), edge("b", "c"), edge("c", "d")];
  const visible = visibleBlastEdges(edges, new Set(["a", "b", "c"]));
  assert.deepEqual(visible.map(({ index }) => index), [0, 1]);
  assert.equal(edgeId(0), "e0");
  assert.equal(edgeId(11), "e11");
  assert.deepEqual(visibleBlastEdges(edges, new Set(["a"])), []);
});

test("all security paths highlight seeds, their 1-hop neighbors and touching edges", () => {
  const nodes = [
    layer({ id: "a", security: ["F1"] }),
    layer({ id: "b" }),
    layer({ id: "c", security: ["F2"] }),
    layer({ id: "d" }),
  ];
  const edges = [edge("a", "b"), edge("b", "c"), edge("c", "d"), edge("a", "c"), edge("b", "d")];
  const all = computeHighlight(nodes, edges, { securityMode: true, activeFinding: null });
  assert.ok(all);
  assert.deepEqual([...all.nodes].sort(), ["a", "b", "c", "d"]);
  assert.deepEqual([...all.edges].sort(), ["e0", "e1", "e2", "e3"]);

  const f1 = computeHighlight(nodes, edges, { securityMode: true, activeFinding: "F1" });
  assert.ok(f1);
  assert.deepEqual([...f1.nodes].sort(), ["a", "b", "c"]);
  assert.deepEqual([...f1.edges].sort(), ["e0", "e3"]);
});

test("highlight is null when disabled, absent or has nothing to show", () => {
  const nodes = [layer({ id: "a", security: ["F1"] }), layer({ id: "b" })];
  assert.equal(computeHighlight(nodes, [], { securityMode: false, activeFinding: "F1" }), null);
  assert.equal(computeHighlight([layer({ id: "b" })], [], { securityMode: true, activeFinding: null }), null);
  assert.equal(computeHighlight(nodes, [], { securityMode: true, activeFinding: "missing" }), null);
});

test("relationship lookup reports in/out direction with stable indices", () => {
  const edges = [edge("x", "b"), edge("b", "y"), edge("b", "b", "impacted")];
  const touching = neighborEdges("b", edges);
  assert.deepEqual(
    touching.map(({ index, direction }) => [index, direction]),
    [[0, "in"], [1, "out"], [2, "out"]],
  );
  assert.deepEqual(neighborEdges("nobody", edges), []);
});

function overlaps(a, b) {
  return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
}

test("connector sides route forward, reverse, vertical and self-loop relationships cleanly", () => {
  const changedA = layer({ id: "a" });
  const changedB = layer({ id: "b" });
  const upstream = file("u", "upstream");
  const impacted = file("i", "impacted");
  assert.deepEqual(edgeHandles(upstream, changedA, new Map()), { sourceHandle: "out-right", targetHandle: "in-left" });
  assert.deepEqual(edgeHandles(changedA, impacted, new Map()), { sourceHandle: "out-right", targetHandle: "in-left" });
  assert.deepEqual(edgeHandles(impacted, changedA, new Map()), { sourceHandle: "out-left", targetHandle: "in-right" });
  assert.deepEqual(edgeHandles(changedA, changedB, new Map([["a", { x: 0, y: 16 }], ["b", { x: 0, y: 120 }]])), {
    sourceHandle: "out-bottom",
    targetHandle: "in-top",
  });
  assert.deepEqual(edgeHandles(changedB, changedA, new Map([["a", { x: 0, y: 16 }], ["b", { x: 0, y: 120 }]])), {
    sourceHandle: "out-top",
    targetHandle: "in-bottom",
  });
  assert.deepEqual(edgeHandles(changedA, changedB, new Map([["a", { x: 0, y: 16 }], ["b", { x: 0, y: 400 }]])), {
    sourceHandle: "out-right",
    targetHandle: "in-right",
  });
  assert.deepEqual(edgeHandles(changedA, changedA, new Map()), { sourceHandle: "out-right", targetHandle: "in-right" });
});

test("layout orders columns left-to-right, skips empty columns and never overlaps cards", () => {
  const nodes = [
    layer({ id: "l1", security: ["F1"] }),
    layer({ id: "l2", lines: 300 }),
    layer({ id: "l3" }),
    file("u1", "upstream"),
    file("u2", "upstream"),
    file("i1", "impacted"),
  ];
  const positions = layoutBlastGraph(nodes, [edge("u1", "l1", "upstream"), edge("l1", "i1", "changed")]);
  assert.equal(positions.size, nodes.length);
  const x = (id) => positions.get(id).x;
  assert.ok(x("u1") < x("l2"));
  assert.ok(x("l2") < x("i1"));
  const rects = nodes.map((node) => ({
    id: node.id,
    x: x(node.id),
    y: positions.get(node.id).y,
    w: nodeWidth(node),
    h: nodeHeight(node),
  }));
  for (let i = 0; i < rects.length; i += 1) {
    for (let j = i + 1; j < rects.length; j += 1) {
      assert.equal(overlaps(rects[i], rects[j]), false, `${rects[i].id} overlaps ${rects[j].id}`);
    }
  }
  const again = layoutBlastGraph(nodes, [edge("u1", "l1", "upstream"), edge("l1", "i1", "changed")]);
  for (const node of nodes) assert.deepEqual(again.get(node.id), positions.get(node.id));
});

test("layout respects all four columns when present", () => {
  const nodes = [file("u", "upstream"), layer({ id: "c" }), file("d", "downstream"), file("i", "impacted")];
  const positions = layoutBlastGraph(nodes, []);
  const xs = ["u", "c", "d", "i"].map((id) => positions.get(id).x);
  assert.ok(xs[0] < xs[1] && xs[1] < xs[2] && xs[2] < xs[3], `unexpected column xs: ${xs}`);
});

test("barycenter sweeps untangle crossing relationships and ignore missing endpoints", () => {
  const nodes = [file("u1", "upstream"), file("u2", "upstream"), layer({ id: "l1" }), layer({ id: "l2" })];
  const edges = [edge("u1", "l2"), edge("u2", "l1"), edge("missing", "l1"), edge("l1", "nowhere")];
  const pos = layoutBlastGraph(nodes, edges);
  const y = (id) => pos.get(id).y;
  assert.ok(y("u1") < y("u2"), "upstream order follows the connected cards");
  assert.ok(y("l2") < y("l1"), "changed cards are ordered to avoid crossing the upstream links");
});
