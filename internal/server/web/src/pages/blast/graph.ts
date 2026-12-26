import type { BlastEdge, BlastNode, SecurityConcern } from "../../types";

// ---------- impact vocabulary ----------

export type BlastImpact = "changed" | "upstream" | "downstream" | "impacted";
export type BlastColumn = BlastImpact;

export const IMPACT_ORDER: readonly BlastImpact[] = [
  "upstream",
  "changed",
  "downstream",
  "impacted",
];

export const IMPACT_LABEL: Record<BlastImpact, string> = {
  changed: "Changed",
  upstream: "Upstream",
  downstream: "Downstream",
  impacted: "Potentially impacted",
};

/** One color per impact kind — used for both nodes and relationship lines. */
export const IMPACT_COLOR: Record<BlastImpact, string> = {
  changed: "#8b8b94",
  upstream: "#3fb970",
  downstream: "#60a5fa",
  impacted: "#f16a5f",
};

// ---------- node sizing ----------

export const NODE_WIDTH = { layer: 264, file: 236 } as const;
export const NODE_HEIGHT = { layer: 88, file: 80 } as const;

const LAYOUT_PADDING = 16;
const COLUMN_GAP = 56;
const ROW_GAP = 16;

export type Point = { x: number; y: number };

export function normalizeImpact(impact?: string): BlastImpact {
  return impact === "upstream" || impact === "downstream" || impact === "impacted"
    ? impact
    : "changed";
}

export function nodeImpact(node: BlastNode): BlastImpact {
  return normalizeImpact(node.impact);
}

/** Layers are the changed components; files sit in their impact column. */
export function nodeColumn(node: BlastNode): BlastColumn {
  return node.kind === "layer" ? "changed" : nodeImpact(node);
}

export function impactLabel(impact?: string): string {
  return IMPACT_LABEL[normalizeImpact(impact)];
}

export function nodeWidth(node: BlastNode): number {
  return node.kind === "layer" ? NODE_WIDTH.layer : NODE_WIDTH.file;
}

export function nodeHeight(node: BlastNode): number {
  return node.kind === "layer" ? NODE_HEIGHT.layer : NODE_HEIGHT.file;
}

// ---------- prioritization ----------

/** Heuristic ordering used by the list and column stacking — never shown as a
 * score: security findings weigh most, then dependents, size, and impact. */
export function riskScore(node: BlastNode): number {
  const findings = (node.security?.length ?? 0) * 24;
  const dependents = (node.dependents ?? 0) * 3;
  const lines = (node.lines ?? 0) / 220;
  const impacted = nodeImpact(node) === "impacted" ? 12 : 0;
  return findings + dependents + lines + impacted;
}

function compareRisk(a: BlastNode, b: BlastNode): number {
  return riskScore(b) - riskScore(a) || a.id.localeCompare(b.id);
}

export function rankBlastNodes(nodes: BlastNode[]): BlastNode[] {
  return [...nodes].sort(compareRisk);
}

export function impactCounts(nodes: BlastNode[]): Record<BlastImpact, number> {
  const counts: Record<BlastImpact, number> = {
    changed: 0,
    upstream: 0,
    downstream: 0,
    impacted: 0,
  };
  for (const node of nodes) counts[nodeColumn(node)] += 1;
  return counts;
}

export function overallRisk(
  concerns: SecurityConcern[],
  nodes: BlastNode[],
): { label: string; tone: "red" | "orange" | "yellow" | "green" } {
  if (concerns.some((c) => c.severity === "Critical")) return { label: "Critical risk", tone: "red" };
  if (concerns.some((c) => c.severity === "High")) return { label: "High risk", tone: "red" };
  if (nodes.some((n) => nodeImpact(n) === "impacted")) {
    return { label: "Medium risk", tone: "orange" };
  }
  if (concerns.length > 0 || nodes.length > 0) return { label: "Low risk", tone: "yellow" };
  return { label: "No signal", tone: "green" };
}

// ---------- filtering ----------

export function filterBlastNodes(
  nodes: BlastNode[],
  kinds: ReadonlySet<BlastImpact>,
  query: string,
): BlastNode[] {
  const tokens = query
    .trim()
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean);
  return nodes.filter((node) => {
    if (!kinds.has(nodeColumn(node))) return false;
    if (tokens.length === 0) return true;
    const haystack = [
      node.title,
      node.sub ?? "",
      node.filePath ?? "",
      node.why ?? "",
      ...(node.security ?? []),
      ...(node.tags ?? []),
    ]
      .join(" ")
      .toLowerCase();
    return tokens.every((token) => haystack.includes(token));
  });
}

export type IndexedEdge = { edge: BlastEdge; index: number };

/** Edges only survive when both endpoints survived the current filters. */
export function visibleBlastEdges(
  edges: BlastEdge[],
  visibleIds: ReadonlySet<string>,
): IndexedEdge[] {
  const out: IndexedEdge[] = [];
  edges.forEach((edge, index) => {
    if (visibleIds.has(edge.from) && visibleIds.has(edge.to)) out.push({ edge, index });
  });
  return out;
}

export function edgeId(index: number): string {
  return `e${index}`;
}

// ---------- security highlight ----------

export type Highlight = { nodes: Set<string>; edges: Set<string> };

export type BlastSelection =
  | { kind: "node"; id: string }
  | { kind: "edge"; index: number }
  | { kind: "finding"; id: string }
  | null;

/**
 * A finding (or all security paths when no finding is active) lights up the
 * nodes carrying it plus their 1-hop neighbors and the edges touching a seed.
 * Returns null when there is nothing meaningful to highlight so the graph
 * stays fully visible instead of dimming everything.
 */
export function computeHighlight(
  nodes: BlastNode[],
  edges: BlastEdge[],
  opts: { securityMode: boolean; activeFinding: string | null },
): Highlight | null {
  if (!opts.securityMode) return null;
  const nodeIds = new Set(nodes.map((node) => node.id));
  const seeds = new Set<string>();
  for (const node of nodes) {
    const hasFinding = opts.activeFinding
      ? (node.security ?? []).includes(opts.activeFinding)
      : (node.security?.length ?? 0) > 0;
    if (hasFinding) seeds.add(node.id);
  }
  if (seeds.size === 0) return null;

  const keepNodes = new Set(seeds);
  const keepEdges = new Set<string>();
  edges.forEach((edge, index) => {
    if (!nodeIds.has(edge.from) || !nodeIds.has(edge.to)) return;
    if (!seeds.has(edge.from) && !seeds.has(edge.to)) return;
    keepNodes.add(edge.from);
    keepNodes.add(edge.to);
    keepEdges.add(edgeId(index));
  });
  return { nodes: keepNodes, edges: keepEdges };
}

// ---------- relationships ----------

export type NeighborEdge = IndexedEdge & { direction: "in" | "out" };

/** Every relationship touching a node, in source-data order. */
export function neighborEdges(nodeId: string, edges: BlastEdge[]): NeighborEdge[] {
  const out: NeighborEdge[] = [];
  edges.forEach((edge, index) => {
    if (edge.from !== nodeId && edge.to !== nodeId) return;
    out.push({ edge, index, direction: edge.from === nodeId ? "out" : "in" });
  });
  return out;
}

export function otherEndpoint(edge: BlastEdge, nodeId: string): string {
  return edge.from === nodeId ? edge.to : edge.from;
}

/**
 * Pick connector sides so arrows read cleanly without looping over cards:
 * forward links leave right and enter left, reverse links leave left and enter
 * right, and links inside one column run straight vertical when adjacent.
 */
export function edgeHandles(
  source: BlastNode,
  target: BlastNode,
  positions: ReadonlyMap<string, Point>,
): { sourceHandle: string; targetHandle: string } {
  if (source.id === target.id) {
    return { sourceHandle: "out-right", targetHandle: "in-right" };
  }
  const sourceColumn = IMPACT_ORDER.indexOf(nodeColumn(source));
  const targetColumn = IMPACT_ORDER.indexOf(nodeColumn(target));
  if (targetColumn > sourceColumn) {
    return { sourceHandle: "out-right", targetHandle: "in-left" };
  }
  if (targetColumn < sourceColumn) {
    return { sourceHandle: "out-left", targetHandle: "in-right" };
  }
  const sourcePos = positions.get(source.id);
  const targetPos = positions.get(target.id);
  if (sourcePos && targetPos) {
    const adjacent =
      Math.abs(targetPos.y - sourcePos.y) <=
      Math.max(nodeHeight(source), nodeHeight(target)) + ROW_GAP + 1;
    if (adjacent) {
      return targetPos.y >= sourcePos.y
        ? { sourceHandle: "out-bottom", targetHandle: "in-top" }
        : { sourceHandle: "out-top", targetHandle: "in-bottom" };
    }
  }
  return { sourceHandle: "out-right", targetHandle: "in-right" };
}

// ---------- layered layout ----------

/**
 * Deterministic left-to-right layered layout:
 *   upstream → changed → downstream → impacted
 * Empty columns are skipped, cards never overlap, and two barycenter sweeps
 * order each column by its neighbors to reduce edge crossings. Long edge
 * labels are never drawn on the canvas, so they cannot collide there either.
 */
export function layoutBlastGraph(nodes: BlastNode[], edges: BlastEdge[]): Map<string, Point> {
  const columns: Record<BlastImpact, BlastNode[]> = {
    upstream: [],
    changed: [],
    downstream: [],
    impacted: [],
  };
  const nodeIds = new Set(nodes.map((node) => node.id));
  for (const node of nodes) columns[nodeColumn(node)].push(node);
  for (const kind of IMPACT_ORDER) columns[kind].sort(compareRisk);

  const presentColumns = IMPACT_ORDER.filter((kind) => columns[kind].length > 0);

  const adjacency = new Map<string, string[]>();
  for (const node of nodes) adjacency.set(node.id, []);
  for (const edge of edges) {
    if (!nodeIds.has(edge.from) || !nodeIds.has(edge.to)) continue;
    adjacency.get(edge.from)!.push(edge.to);
    if (edge.from !== edge.to) adjacency.get(edge.to)!.push(edge.from);
  }

  const sortColumnByNeighbor = (column: BlastImpact, neighborColumn: BlastImpact) => {
    if (columns[neighborColumn].length === 0) return;
    const neighborPos = new Map(columns[neighborColumn].map((node, i) => [node.id, i]));
    const currentPos = new Map(columns[column].map((node, i) => [node.id, i]));
    const barycenter = new Map<string, number | null>();
    for (const node of columns[column]) {
      const positions = (adjacency.get(node.id) ?? [])
        .map((id) => neighborPos.get(id))
        .filter((value): value is number => value != null);
      barycenter.set(
        node.id,
        positions.length
          ? positions.reduce((sum, value) => sum + value, 0) / positions.length
          : null,
      );
    }
    columns[column].sort((a, b) => {
      const ba = barycenter.get(a.id);
      const bb = barycenter.get(b.id);
      if (ba == null && bb == null) return (currentPos.get(a.id) ?? 0) - (currentPos.get(b.id) ?? 0);
      if (ba == null) return 1;
      if (bb == null) return -1;
      if (ba !== bb) return ba - bb;
      return (currentPos.get(a.id) ?? 0) - (currentPos.get(b.id) ?? 0);
    });
  };

  for (let pass = 0; pass < 2; pass += 1) {
    for (let i = 1; i < presentColumns.length; i += 1) {
      sortColumnByNeighbor(presentColumns[i], presentColumns[i - 1]);
    }
    for (let i = presentColumns.length - 2; i >= 0; i -= 1) {
      sortColumnByNeighbor(presentColumns[i], presentColumns[i + 1]);
    }
  }

  const positions = new Map<string, Point>();
  let x = LAYOUT_PADDING;
  for (const column of presentColumns) {
    const columnWidth = Math.max(...columns[column].map(nodeWidth));
    let y = LAYOUT_PADDING;
    for (const node of columns[column]) {
      positions.set(node.id, {
        x: x + (columnWidth - nodeWidth(node)) / 2,
        y,
      });
      y += nodeHeight(node) + ROW_GAP;
    }
    x += columnWidth + COLUMN_GAP;
  }
  return positions;
}
