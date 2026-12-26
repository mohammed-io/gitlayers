import { useMemo, useState, type ReactNode } from "react";
import type { BlastEdge, BlastNode, Layer, SecurityConcern } from "../../types";
import { PipelineBanner } from "../../components/PipelineStatus";
import { Chip, Dot } from "../../ui/kit";
import {
  IconArrowUpRight,
  IconCheck,
  IconChevronLeft,
  IconCopy,
  IconFile,
  IconLayers,
  IconShield,
} from "../../ui/icons";
import {
  IMPACT_COLOR,
  IMPACT_LABEL,
  impactLabel,
  neighborEdges,
  nodeImpact,
  normalizeImpact,
  otherEndpoint,
  type BlastSelection,
} from "./graph";

type Props = {
  concerns: SecurityConcern[];
  selected: BlastSelection;
  securityMode: boolean;
  nodes: BlastNode[];
  edges: BlastEdge[];
  layersById: Map<number, Layer>;
  showMapAction: boolean;
  onSelectNode: (id: string) => void;
  onSelectEdge: (index: number) => void;
  onSelectFinding: (id: string) => void;
  onClearSelection: () => void;
  onToggleAllSecurity: () => void;
  onOpenLayer: (layerId?: number) => void;
  onShowOnMap: () => void;
};

function SectionLabel({ children }: { children: ReactNode }) {
  return <h3 className="mb-2 text-xs font-medium text-txt-lo">{children}</h3>;
}

const ACTION_CLS =
  "focus-ring inline-flex min-h-11 items-center justify-center gap-1.5 rounded-md border border-ink-500 px-3 text-sm text-txt-mid hover:bg-ink-800 hover:text-txt-hi xl:min-h-9";

function FindingsList({
  concerns,
  selectedFindingId,
  securityMode,
  onSelectFinding,
  onToggleAllSecurity,
}: {
  concerns: SecurityConcern[];
  selectedFindingId: string | null;
  securityMode: boolean;
  onSelectFinding: (id: string) => void;
  onToggleAllSecurity: () => void;
}) {
  const allPathsActive = securityMode && selectedFindingId == null;
  if (concerns.length === 0) {
    return (
      <div className="space-y-3 p-4">
        <PipelineBanner passName="security" what="Security analysis" />
        <p className="text-sm leading-relaxed text-txt-lo">
          Changed code structure — no security findings matched this graph. The map still shows how
          changed components connect to upstream and downstream code.
        </p>
      </div>
    );
  }
  return (
    <div>
      <button
        type="button"
        onClick={onToggleAllSecurity}
        aria-pressed={allPathsActive}
        className={`flex min-h-11 w-full items-center gap-2 border-b border-ink-700 px-4 py-2.5 text-left text-xs hover:bg-ink-800 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-acc-blue xl:min-h-9 ${
          allPathsActive ? "text-txt-hi" : "text-txt-lo"
        }`}
      >
        <span
          className={`flex h-4 w-4 shrink-0 items-center justify-center rounded border ${
            allPathsActive
              ? "border-acc-blue bg-acc-blue/15 text-acc-blue"
              : "border-ink-500"
          }`}
        >
          {allPathsActive ? <IconCheck size={11} /> : null}
        </span>
        <IconShield size={13} className="shrink-0" />
        Highlight all security paths
      </button>
      {concerns.map((concern) => {
        const active = selectedFindingId === concern.id;
        const components = concern.files.length || 1;
        return (
          <button
            key={concern.id}
            type="button"
            onClick={() => onSelectFinding(concern.id)}
            aria-pressed={active}
            className={`block w-full border-b border-ink-700 px-4 py-3 text-left hover:bg-ink-800 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-acc-blue ${
              active ? "bg-ink-800" : ""
            }`}
          >
            <span className="flex items-center gap-2">
              <span className="font-mono text-xs text-purple-300">{concern.id}</span>
              <Chip tone="red">{concern.severity.toUpperCase()}</Chip>
              <span className="ml-auto flex items-center gap-1.5 text-xs text-txt-lo">
                {components} {components === 1 ? "component" : "components"}
                {active ? <IconCheck size={12} className="text-acc-blue" /> : null}
              </span>
            </span>
            <span className="mt-1.5 block text-sm font-medium leading-snug text-txt-hi">
              {concern.title}
            </span>
            <span className="mt-1 line-clamp-3 block text-[13px] leading-relaxed text-txt-lo">
              {concern.detail}
            </span>
          </button>
        );
      })}
      <p className="px-4 py-3 text-xs leading-relaxed text-txt-lo">
        Select a finding to focus its path on the map.
      </p>
    </div>
  );
}

function useCopyPath() {
  const [copied, setCopied] = useState<string | null>(null);
  const copy = (path: string) => {
    void navigator.clipboard?.writeText(path).then(
      () => {
        setCopied(path);
        window.setTimeout(() => setCopied((cur) => (cur === path ? null : cur)), 1200);
      },
      () => {},
    );
  };
  return { copied, copy };
}

function EvidencePaths({
  paths,
  total,
  copied,
  onCopy,
}: {
  paths: string[];
  total: number;
  copied: string | null;
  onCopy: (path: string) => void;
}) {
  if (paths.length === 0) return null;
  return (
    <div className="mt-5">
      <SectionLabel>Evidence</SectionLabel>
      <div className="flex flex-col gap-1">
        {paths.map((path) => (
          <div
            key={path}
            className="flex min-h-11 items-center justify-between gap-2 rounded-md border border-ink-700 bg-ink-850 pl-2.5 pr-1 xl:min-h-9"
          >
            <span className="truncate font-mono text-xs text-txt-mid" title={path}>
              {path}
            </span>
            <button
              type="button"
              onClick={() => onCopy(path)}
              aria-label={copied === path ? `Copied ${path}` : `Copy ${path}`}
              title="Copy path"
              className="focus-ring flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-txt-lo hover:bg-ink-700 hover:text-txt-hi xl:h-8 xl:w-8"
            >
              {copied === path ? <IconCheck size={13} /> : <IconCopy size={13} />}
            </button>
          </div>
        ))}
        {total > paths.length ? (
          <p className="text-xs text-txt-lo">+ {total - paths.length} more files</p>
        ) : null}
      </div>
    </div>
  );
}

function NodeInspector({
  node,
  concerns,
  nodes,
  edges,
  layersById,
  showMapAction,
  copied,
  onCopy,
  onSelectEdge,
  onSelectFinding,
  onOpenLayer,
  onShowOnMap,
}: {
  node: BlastNode;
  concerns: SecurityConcern[];
  nodes: BlastNode[];
  edges: BlastEdge[];
  layersById: Map<number, Layer>;
  showMapAction: boolean;
  copied: string | null;
  onCopy: (path: string) => void;
  onSelectEdge: (index: number) => void;
  onSelectFinding: (id: string) => void;
  onOpenLayer: (layerId?: number) => void;
  onShowOnMap: () => void;
}) {
  const nodeById = useMemo(() => new Map(nodes.map((item) => [item.id, item])), [nodes]);
  const impact = nodeImpact(node);
  const layer = node.kind === "layer" ? layersById.get(node.layerId ?? -1) : undefined;
  const layerId = node.layerId ?? layer?.id;
  const description = node.why ?? layer?.description;
  const securityIds = node.security ?? [];
  const linkedConcerns = securityIds
    .map((id) => concerns.find((concern) => concern.id === id))
    .filter((concern): concern is SecurityConcern => Boolean(concern));
  const missingReferences = securityIds.filter(
    (id) => !concerns.some((concern) => concern.id === id),
  );
  const relations = neighborEdges(node.id, edges);
  const allPaths = layer?.files.map((file) => file.path) ?? (node.filePath ? [node.filePath] : []);
  const evidence = allPaths.slice(0, 8);

  return (
    <div className="p-4">
      <div className="flex items-center gap-1.5 text-xs text-txt-lo">
        {node.kind === "layer" ? <IconLayers size={13} /> : <IconFile size={13} />}
        <span>{node.kind === "layer" ? "Layer" : "File"}</span>
        <span aria-hidden>·</span>
        <span className="inline-flex items-center gap-1.5">
          <Dot color={IMPACT_COLOR[impact]} label={impactLabel(impact)} />
          {impactLabel(impact)}
        </span>
      </div>
      <h2 className="mt-1.5 text-lg font-semibold leading-snug text-txt-hi">{node.title}</h2>
      {node.sub ? <div className="mt-0.5 text-xs text-txt-lo">{node.sub}</div> : null}
      {node.filePath ? (
        <div className="mt-0.5 break-all font-mono text-xs text-txt-lo">{node.filePath}</div>
      ) : null}
      {description ? (
        <p className="mt-3 text-sm leading-relaxed text-txt-mid">{description}</p>
      ) : null}
      {(node.tags?.length ?? 0) > 0 ? (
        <div className="mt-2 text-xs text-txt-lo">Tags: {node.tags!.join(" · ")}</div>
      ) : null}

      <dl className="mt-4 grid grid-cols-3 gap-2 text-center">
        <div className="rounded-md border border-ink-700 bg-ink-850 px-1 py-2">
          <dd className="font-mono text-sm tabular-nums text-txt-hi">{node.lines ?? 0}</dd>
          <dt className="text-xs text-txt-lo">lines</dt>
        </div>
        <div className="rounded-md border border-ink-700 bg-ink-850 px-1 py-2">
          <dd className="font-mono text-sm tabular-nums text-txt-hi">
            {node.dependents ?? "—"}
          </dd>
          <dt className="text-xs text-txt-lo">dependents</dt>
        </div>
        <div className="rounded-md border border-ink-700 bg-ink-850 px-1 py-2">
          <dd className="font-mono text-sm tabular-nums text-txt-hi">{securityIds.length}</dd>
          <dt className="text-xs text-txt-lo">findings</dt>
        </div>
      </dl>

      {securityIds.length > 0 ? (
        <div className="mt-5">
          <SectionLabel>Linked findings</SectionLabel>
          {linkedConcerns.length > 0 ? (
            <div className="flex flex-col gap-1.5">
              {linkedConcerns.map((concern) => (
                <button
                  key={concern.id}
                  type="button"
                  onClick={() => onSelectFinding(concern.id)}
                  className="focus-ring rounded-md border border-ink-700 bg-ink-850 p-2.5 text-left hover:border-ink-500 hover:bg-ink-800"
                >
                  <span className="flex items-center gap-2">
                    <span className="font-mono text-xs text-purple-300">{concern.id}</span>
                    <Chip tone="red">{concern.severity.toUpperCase()}</Chip>
                  </span>
                  <span className="mt-1 block text-[13px] font-medium leading-snug text-txt-hi">
                    {concern.title}
                  </span>
                </button>
              ))}
            </div>
          ) : null}
          {missingReferences.length > 0 ? (
            <p className="mt-1.5 text-xs leading-relaxed text-txt-lo">
              Also referenced in evidence:{" "}
              <span className="font-mono text-txt-mid">{missingReferences.join(", ")}</span>
            </p>
          ) : null}
        </div>
      ) : null}

      <div className="mt-5">
        <SectionLabel>Relationships</SectionLabel>
        {relations.length === 0 ? (
          <p className="text-[13px] text-txt-lo">No relationships recorded for this component.</p>
        ) : (
          <div className="flex flex-col gap-1.5">
            {relations.map(({ edge, index, direction }) => {
              const otherId = otherEndpoint(edge, node.id);
              const otherTitle = nodeById.get(otherId)?.title ?? otherId;
              const kind = normalizeImpact(edge.kind);
              return (
                <button
                  key={`${edge.from}-${edge.to}-${index}`}
                  type="button"
                  onClick={() => onSelectEdge(index)}
                  className="focus-ring rounded-md border border-ink-700 bg-ink-850 p-2.5 text-left hover:border-ink-500 hover:bg-ink-800"
                >
                  <span className="flex items-center gap-1.5 text-xs text-txt-lo">
                    <Dot color={IMPACT_COLOR[kind]} label={IMPACT_LABEL[kind]} />
                    <span>
                      {direction === "out" ? "To" : "From"} · {impactLabel(kind)}
                    </span>
                  </span>
                  <span className="mt-0.5 block truncate text-[13px] font-medium text-txt-hi">
                    {otherTitle}
                  </span>
                  {edge.label ? (
                    <span className="mt-0.5 line-clamp-2 block text-xs leading-relaxed text-txt-lo">
                      {edge.label}
                    </span>
                  ) : null}
                </button>
              );
            })}
          </div>
        )}
      </div>

      <EvidencePaths paths={evidence} total={allPaths.length} copied={copied} onCopy={onCopy} />

      <div className="mt-5 flex flex-wrap gap-2">
        {layerId != null ? (
          <button type="button" onClick={() => onOpenLayer(layerId)} className={ACTION_CLS}>
            Open in layer <IconArrowUpRight size={13} />
          </button>
        ) : null}
        {showMapAction ? (
          <button type="button" onClick={onShowOnMap} className={ACTION_CLS}>
            Show on map
          </button>
        ) : null}
      </div>
    </div>
  );
}

function EdgeInspector({
  edge,
  nodes,
  showMapAction,
  onSelectNode,
  onShowOnMap,
}: {
  edge: BlastEdge;
  nodes: BlastNode[];
  showMapAction: boolean;
  onSelectNode: (id: string) => void;
  onShowOnMap: () => void;
}) {
  const kind = normalizeImpact(edge.kind);
  const fromTitle = nodes.find((node) => node.id === edge.from)?.title ?? edge.from;
  const toTitle = nodes.find((node) => node.id === edge.to)?.title ?? edge.to;
  const tone: "red" | "blue" | "green" | "neutral" =
    kind === "impacted" ? "red" : kind === "downstream" ? "blue" : kind === "upstream" ? "green" : "neutral";
  return (
    <div className="p-4">
      <div className="text-xs text-txt-lo">Relationship</div>
      <h2 className="mt-1.5 text-base font-semibold leading-snug text-txt-hi">
        {fromTitle} <span className="text-txt-lo">→</span> {toTitle}
      </h2>
      <div className="mt-2 flex flex-wrap items-center gap-1.5">
        <Chip tone={tone}>{IMPACT_LABEL[kind]}</Chip>
        {edge.badge ? <Chip tone="neutral">{edge.badge}</Chip> : null}
        {edge.confidence ? <Chip tone="neutral">{edge.confidence} confidence</Chip> : null}
      </div>
      {edge.label ? (
        <p className="mt-3 text-sm leading-relaxed text-txt-mid">{edge.label}</p>
      ) : null}
      <p className="mt-2 text-xs leading-relaxed text-txt-lo">
        {edge.detail ??
          "Evidence-backed connection for this review — it does not by itself mean a defect."}
      </p>
      <div className="mt-4 flex flex-col gap-2">
        <button
          type="button"
          onClick={() => onSelectNode(edge.from)}
          className="focus-ring rounded-md border border-ink-700 bg-ink-850 p-2.5 text-left hover:border-ink-500 hover:bg-ink-800"
        >
          <span className="block text-xs text-txt-lo">Inspect source</span>
          <span className="mt-0.5 block truncate text-[13px] font-medium text-txt-hi">
            {fromTitle}
          </span>
        </button>
        <button
          type="button"
          onClick={() => onSelectNode(edge.to)}
          className="focus-ring rounded-md border border-ink-700 bg-ink-850 p-2.5 text-left hover:border-ink-500 hover:bg-ink-800"
        >
          <span className="block text-xs text-txt-lo">Inspect target</span>
          <span className="mt-0.5 block truncate text-[13px] font-medium text-txt-hi">
            {toTitle}
          </span>
        </button>
      </div>
      {showMapAction ? (
        <div className="mt-4">
          <button type="button" onClick={onShowOnMap} className={ACTION_CLS}>
            Show on map
          </button>
        </div>
      ) : null}
    </div>
  );
}

function FindingInspector({
  concern,
  showMapAction,
  onOpenLayer,
  onShowOnMap,
}: {
  concern: SecurityConcern;
  showMapAction: boolean;
  onOpenLayer: (layerId?: number) => void;
  onShowOnMap: () => void;
}) {
  return (
    <div className="p-4">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-xs text-txt-lo">Security finding</span>
        <span className="rounded border border-purple-400/40 px-1.5 font-mono text-xs text-purple-300">
          {concern.id}
        </span>
        <Chip tone="red">{concern.severity.toUpperCase()}</Chip>
      </div>
      <h2 className="mt-1.5 text-lg font-semibold leading-snug text-txt-hi">{concern.title}</h2>
      <p className="mt-2 text-sm leading-relaxed text-txt-mid">{concern.detail}</p>
      <div className="mt-3 text-xs leading-relaxed text-txt-lo">
        {concern.files.join(" · ")}
        {concern.extra ? ` · ${concern.extra}` : ""}
      </div>
      {concern.evidence?.length ? (
        <div className="mt-4">
          <SectionLabel>Evidence</SectionLabel>
          <div className="flex flex-wrap gap-1.5">
            {concern.evidence.map((item) => (
              <span
                key={item}
                className="rounded border border-ink-700 bg-ink-850 px-1.5 py-0.5 font-mono text-xs text-txt-mid"
              >
                {item}
              </span>
            ))}
          </div>
        </div>
      ) : null}
      <div className="mt-4 flex flex-wrap gap-2">
        {concern.layerId ? (
          <button
            type="button"
            onClick={() => onOpenLayer(concern.layerId)}
            className={ACTION_CLS}
          >
            Open in layer {concern.layerId} <IconArrowUpRight size={13} />
          </button>
        ) : null}
        {showMapAction ? (
          <button type="button" onClick={onShowOnMap} className={ACTION_CLS}>
            Show on map
          </button>
        ) : null}
      </div>
    </div>
  );
}

function EmptyInspector() {
  return (
    <div className="p-6 text-center">
      <IconShield size={20} className="mx-auto text-txt-lo" />
      <h2 className="mt-2 text-sm font-medium text-txt-hi">Select a component or relationship</h2>
      <p className="mt-1 text-xs leading-relaxed text-txt-lo">
        Select a card to see why it matters and its evidence. Select an arrow to inspect the
        relationship type and confidence.
      </p>
    </div>
  );
}

export function BlastContext({
  concerns,
  selected,
  securityMode,
  nodes,
  edges,
  layersById,
  showMapAction,
  onSelectNode,
  onSelectEdge,
  onSelectFinding,
  onClearSelection,
  onToggleAllSecurity,
  onOpenLayer,
  onShowOnMap,
}: Props) {
  const { copied, copy } = useCopyPath();
  const selectedFindingId = selected?.kind === "finding" ? selected.id : null;
  const selectedNode = selected?.kind === "node" ? nodes.find((n) => n.id === selected.id) : null;
  const selectedEdge =
    selected?.kind === "edge" && selected.index >= 0 && selected.index < edges.length
      ? edges[selected.index]
      : null;
  const selectedFinding =
    selectedFindingId != null
      ? concerns.find((concern) => concern.id === selectedFindingId) ?? null
      : null;
  let body: ReactNode;
  if (selectedNode) {
    body = (
      <NodeInspector
        node={selectedNode}
        concerns={concerns}
        nodes={nodes}
        edges={edges}
        layersById={layersById}
        showMapAction={showMapAction}
        copied={copied}
        onCopy={copy}
        onSelectEdge={onSelectEdge}
        onSelectFinding={onSelectFinding}
        onOpenLayer={onOpenLayer}
        onShowOnMap={onShowOnMap}
      />
    );
  } else if (selectedEdge) {
    body = (
      <EdgeInspector
        edge={selectedEdge}
        nodes={nodes}
        showMapAction={showMapAction}
        onSelectNode={onSelectNode}
        onShowOnMap={onShowOnMap}
      />
    );
  } else if (selectedFinding) {
    body = (
      <FindingInspector
        concern={selectedFinding}
        showMapAction={showMapAction}
        onOpenLayer={onOpenLayer}
        onShowOnMap={onShowOnMap}
      />
    );
  } else if (selected) {
    body = <EmptyInspector />;
  } else {
    body = (
      <FindingsList
        concerns={concerns}
        selectedFindingId={selectedFindingId}
        securityMode={securityMode}
        onSelectFinding={onSelectFinding}
        onToggleAllSecurity={onToggleAllSecurity}
      />
    );
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex min-h-12 shrink-0 items-center gap-2 border-b border-ink-700 px-4">
        {selected ? (
          <>
            <button
              type="button"
              onClick={onClearSelection}
              aria-label="Back to security findings"
              className="focus-ring -ml-2 inline-flex min-h-11 items-center gap-1 rounded-md px-2 text-xs text-txt-lo hover:bg-ink-800 hover:text-txt-hi xl:min-h-8"
            >
              <IconChevronLeft size={14} /> Findings
            </button>
            <span className="ml-auto text-xs font-medium text-txt-lo">Inspector</span>
          </>
        ) : (
          <>
            <IconShield size={14} className="shrink-0 text-txt-lo" />
            <span className="truncate text-sm font-medium text-txt-hi">Security findings</span>
            <span className="ml-auto rounded border border-ink-600 bg-ink-850 px-1.5 font-mono text-xs tabular-nums text-txt-lo">
              {concerns.length}
            </span>
          </>
        )}
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">{body}</div>
    </div>
  );
}
