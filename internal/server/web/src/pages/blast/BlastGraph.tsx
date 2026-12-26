import { useEffect, useMemo, useRef } from "react";
import {
  Background,
  BackgroundVariant,
  Controls,
  Handle,
  MarkerType,
  Position,
  ReactFlow,
  ReactFlowProvider,
  type Edge,
  type Node,
  type NodeProps,
  type ReactFlowInstance,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import type { BlastNode } from "../../types";
import { Dot } from "../../ui/kit";
import { IconFile, IconLayers, IconShield } from "../../ui/icons";
import {
  IMPACT_COLOR,
  edgeHandles,
  edgeId,
  impactLabel,
  layoutBlastGraph,
  nodeHeight,
  nodeImpact,
  nodeWidth,
  normalizeImpact,
  type BlastSelection,
  type Highlight,
  type IndexedEdge,
} from "./graph";

type BlastNodeData = {
  node: BlastNode;
  selected: boolean;
  dimmed: boolean;
};

type BlastFlowNode = Node<BlastNodeData, "blast">;

type Props = {
  nodes: BlastNode[];
  edges: IndexedEdge[];
  selection: BlastSelection;
  highlight: Highlight | null;
  onSelectNode: (id: string) => void;
  onSelectEdge: (index: number) => void;
  onPaneClick: () => void;
  focusNodeId: string | null;
  focusNonce: number;
};

function borderForImpact(node: BlastNode): string {
  switch (nodeImpact(node)) {
    case "impacted":
      return "border-crit/60";
    case "downstream":
      return "border-acc-blue/50";
    case "upstream":
      return "border-acc-green/50";
    default:
      return "border-ink-500";
  }
}

function LayerCard({ node, selected, dimmed }: BlastNodeData) {
  const findings = node.security?.length ?? 0;
  const dependents = node.dependents ?? 0;
  return (
    <div
      title={findings > 0 ? `Security findings: ${node.security!.join(", ")}` : node.title}
      className={`flex h-full w-full flex-col rounded-lg border bg-ink-800 px-3 py-2.5 text-left transition-opacity ${
        borderForImpact(node)
      } ${
        selected
          ? "ring-2 ring-acc-blue ring-offset-2 ring-offset-ink-900"
          : ""
      }`}
      style={{ opacity: dimmed && !selected ? 0.25 : 1 }}
    >
      <div className="flex items-start gap-2">
        <IconLayers size={14} className="mt-0.5 shrink-0 text-txt-lo" />
        <span className="line-clamp-2 text-[13px] font-semibold leading-[1.3] text-txt-hi">
          {node.title}
        </span>
      </div>
      <div className="mt-auto flex items-center gap-2 pt-1.5 text-xs text-txt-lo">
        {findings > 0 ? (
          <span className="inline-flex shrink-0 items-center gap-1 text-crit">
            <IconShield size={12} className="shrink-0" />
            {findings} {findings === 1 ? "finding" : "findings"}
          </span>
        ) : dependents > 0 ? (
          <span className="shrink-0">
            {dependents} dependent{dependents === 1 ? "" : "s"}
          </span>
        ) : null}
        <span className="ml-auto shrink-0 font-mono tabular-nums text-txt-faint">
          {node.lines ?? 0} lines
        </span>
      </div>
    </div>
  );
}

function FileCard({ node, selected, dimmed }: BlastNodeData) {
  const impact = nodeImpact(node);
  return (
    <div
      title={node.filePath ?? node.title}
      className={`flex h-full w-full flex-col rounded-lg border bg-ink-800 px-3 py-2 text-left transition-opacity ${
        borderForImpact(node)
      } ${
        selected
          ? "ring-2 ring-acc-blue ring-offset-2 ring-offset-ink-900"
          : ""
      }`}
      style={{ opacity: dimmed && !selected ? 0.25 : 1 }}
    >
      <div className="flex items-center gap-2">
        <IconFile size={13} className="shrink-0 text-txt-lo" />
        <span className="truncate text-[13px] font-semibold text-txt-hi">{node.title}</span>
      </div>
      {node.filePath ? (
        <div className="mt-0.5 truncate font-mono text-[11px] text-txt-faint">{node.filePath}</div>
      ) : null}
      <div className="mt-auto flex items-center gap-2 pt-1 text-xs text-txt-lo">
        <span className="inline-flex shrink-0 items-center gap-1.5">
          <Dot color={IMPACT_COLOR[impact]} label={impactLabel(impact)} />
          <span>{impactLabel(impact)}</span>
        </span>
        {node.lines != null ? (
          <span className="ml-auto shrink-0 font-mono tabular-nums text-txt-faint">
            {node.lines} lines
          </span>
        ) : null}
      </div>
    </div>
  );
}

function BlastNodeCard({ data }: NodeProps<BlastFlowNode>) {
  const handleCls = "!h-1 !w-1 !border-0 !bg-transparent";
  return (
    <>
      <Handle type="target" id="in-left" position={Position.Left} isConnectable={false} className={handleCls} />
      <Handle type="target" id="in-right" position={Position.Right} isConnectable={false} className={handleCls} />
      <Handle type="target" id="in-top" position={Position.Top} isConnectable={false} className={handleCls} />
      <Handle type="target" id="in-bottom" position={Position.Bottom} isConnectable={false} className={handleCls} />
      {data.node.kind === "layer" ? (
        <LayerCard {...data} />
      ) : (
        <FileCard {...data} />
      )}
      <Handle type="source" id="out-left" position={Position.Left} isConnectable={false} className={handleCls} />
      <Handle type="source" id="out-right" position={Position.Right} isConnectable={false} className={handleCls} />
      <Handle type="source" id="out-top" position={Position.Top} isConnectable={false} className={handleCls} />
      <Handle type="source" id="out-bottom" position={Position.Bottom} isConnectable={false} className={handleCls} />
    </>
  );
}

const nodeTypes = { blast: BlastNodeCard };

function BlastFlow({
  nodes,
  edges,
  selection,
  highlight,
  onSelectNode,
  onSelectEdge,
  onPaneClick,
  focusNodeId,
  focusNonce,
}: Props) {
  const instanceRef = useRef<ReactFlowInstance<BlastFlowNode, Edge> | null>(null);

  const nodeById = useMemo(() => new Map(nodes.map((node) => [node.id, node])), [nodes]);

  const positions = useMemo(
    () => layoutBlastGraph(nodes, edges.map(({ edge }) => edge)),
    [nodes, edges],
  );

  const flowNodes = useMemo<BlastFlowNode[]>(
    () =>
      nodes.map((node) => {
        const selected = selection?.kind === "node" && selection.id === node.id;
        const dimmed = highlight ? !highlight.nodes.has(node.id) : false;
        const findings = node.security?.length ?? 0;
        const ariaLabel =
          node.kind === "layer"
            ? `${node.title}. Changed layer${findings > 0 ? `, ${findings} linked security findings` : ""}.`
            : `${node.title}. ${impactLabel(node.impact)} file.`;
        return {
          id: node.id,
          type: "blast",
          position: positions.get(node.id) ?? { x: 0, y: 0 },
          data: { node, selected, dimmed },
          draggable: false,
          selectable: true,
          connectable: false,
          className:
            "rounded-lg focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-acc-blue focus-visible:ring-offset-2 focus-visible:ring-offset-ink-900",
          style: { width: nodeWidth(node), height: nodeHeight(node) },
          ariaLabel,
        };
      }),
    [nodes, positions, selection, highlight],
  );

  const flowEdges = useMemo<Edge[]>(
    () =>
      edges.map(({ edge, index }) => {
        const id = edgeId(index);
        const kind = normalizeImpact(edge.kind);
        const color = IMPACT_COLOR[kind];
        const selected = selection?.kind === "edge" && selection.index === index;
        const dimmed = highlight ? !highlight.edges.has(id) : false;
        const stroke = selected ? "#ececee" : color;
        const fromTitle = nodeById.get(edge.from)?.title ?? edge.from;
        const toTitle = nodeById.get(edge.to)?.title ?? edge.to;
        const sourceNode = nodeById.get(edge.from);
        const targetNode = nodeById.get(edge.to);
        const handles =
          sourceNode && targetNode
            ? edgeHandles(sourceNode, targetNode, positions)
            : { sourceHandle: "out-right", targetHandle: "in-left" };
        return {
          id,
          source: edge.from,
          target: edge.to,
          sourceHandle: handles.sourceHandle,
          targetHandle: handles.targetHandle,
          type: "smoothstep",
          animated: false,
          selectable: true,
          focusable: true,
          style: {
            stroke,
            strokeWidth: selected ? 3 : 1.5,
            opacity: dimmed ? 0.14 : selected ? 1 : 0.8,
          },
          markerEnd: {
            type: MarkerType.ArrowClosed,
            width: 14,
            height: 14,
            color: stroke,
          },
          interactionWidth: 24,
          ariaLabel: `${impactLabel(kind)} relationship from ${fromTitle} to ${toTitle}`,
        };
      }),
    [edges, nodeById, selection, highlight, positions],
  );

  // Bring a requested node into view (from the ranked list, relationships, or
  // the mobile "Show on map" action) without re-fitting on plain selection.
  // A freshly mounted canvas reports its instance asynchronously, so retry
  // for a few frames before giving up.
  useEffect(() => {
    if (!focusNodeId || focusNonce === 0) return;
    if (!nodes.some((node) => node.id === focusNodeId)) return;
    let cancelled = false;
    let raf = 0;
    let attempts = 0;

    const tick = () => {
      if (cancelled) return;
      const instance = instanceRef.current;
      if (!instance) {
        attempts += 1;
        if (attempts <= 30) raf = requestAnimationFrame(tick);
        return;
      }
      raf = requestAnimationFrame(() => {
        if (cancelled) return;
        const reduce = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
        void instance.fitView({
          nodes: [{ id: focusNodeId }],
          padding: 0.2,
          maxZoom: 1.05,
          duration: reduce ? 0 : 160,
        });
      });
    };

    raf = requestAnimationFrame(tick);
    return () => {
      cancelled = true;
      cancelAnimationFrame(raf);
    };
  }, [focusNodeId, focusNonce, nodes]);

  return (
    <ReactFlow
      nodes={flowNodes}
      edges={flowEdges}
      nodeTypes={nodeTypes}
      onNodeClick={(_, node) => onSelectNode(node.id)}
      onEdgeClick={(_, edge) => onSelectEdge(Number(edge.id.slice(1)))}
      onPaneClick={onPaneClick}
      onInit={(instance) => {
        instanceRef.current = instance;
      }}
      nodesDraggable={false}
      nodesConnectable={false}
      elementsSelectable
      fitView
      fitViewOptions={{ padding: 0.14, maxZoom: 1, minZoom: 0.7 }}
      minZoom={0.4}
      maxZoom={1.5}
      proOptions={{ hideAttribution: true }}
    >
      <Background variant={BackgroundVariant.Dots} gap={22} size={1} color="#232329" />
      <Controls position="bottom-left" showInteractive={false} />
    </ReactFlow>
  );
}

export function BlastGraph(props: Props) {
  return (
    <ReactFlowProvider>
      <BlastFlow {...props} />
    </ReactFlowProvider>
  );
}
