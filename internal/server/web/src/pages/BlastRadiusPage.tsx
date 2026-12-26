import { useEffect, useMemo, useState } from "react";
import { navigate, useRoute } from "../router";
import { useStack } from "../lib/api";
import { formatDuration, usePipeline } from "../lib/pipeline";
import type { BlastEdge, BlastNode, Layer, SecurityConcern } from "../types";
import { routeToHash } from "../types";
import { Chip, Dot } from "../ui/kit";
import {
  IconSearch,
  IconShield,
  IconShieldAlert,
  IconSpinner,
  IconX,
} from "../ui/icons";
import { BlastContext } from "./blast/BlastContext";
import { BlastGraph } from "./blast/BlastGraph";
import { BlastList } from "./blast/BlastList";
import {
  IMPACT_COLOR,
  IMPACT_LABEL,
  IMPACT_ORDER,
  computeHighlight,
  filterBlastNodes,
  impactCounts,
  overallRisk,
  visibleBlastEdges,
  type BlastImpact,
  type BlastSelection,
} from "./blast/graph";

const NO_NODES: BlastNode[] = [];
const NO_EDGES: BlastEdge[] = [];
const NO_LAYERS: Layer[] = [];
const NO_CONCERNS: SecurityConcern[] = [];
const FILTER_ORDER: BlastImpact[] = ["changed", "upstream", "downstream", "impacted"];

function useIsWide() {
  const [wide, setWide] = useState(
    () => window.matchMedia("(min-width: 1280px)").matches,
  );
  useEffect(() => {
    const mq = window.matchMedia("(min-width: 1280px)");
    const onChange = () => setWide(mq.matches);
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, []);
  return wide;
}

/**
 * Empty graph state: while the pipeline is still generating, show the live
 * pass timers instead of the "run the pipeline" dead end — the data is on
 * its way, not missing. Only when every pass settled do we say there is
 * genuinely no blast radius to map.
 */
function EmptyGraphState() {
  const entry = usePipeline();
  const generating =
    entry.status === "ready" &&
    (entry.snapshot.overall === "running" || entry.snapshot.overall === "pending");
  if (generating) {
    const active = entry.snapshot.passes.filter(
      (pass) => pass.status === "running" || pass.status === "pending",
    );
    return (
      <div className="flex h-full items-center justify-center overflow-y-auto p-6">
        <div className="w-full max-w-md rounded-lg border border-ink-700 bg-ink-900 p-5 text-center">
          <IconSpinner size={22} className="mx-auto text-acc-blue" />
          <h2 className="mt-2 text-base font-semibold text-txt-hi">Mapping the blast radius…</h2>
          <p className="mt-1.5 text-sm leading-relaxed text-txt-lo">
            The security and review passes are still running. The graph appears here when their
            findings land.
          </p>
          <div className="mx-auto mt-3 flex max-w-xs flex-col gap-1 text-left">
            {active.map((pass) => {
              const elapsed =
                pass.durationMs > 0
                  ? pass.durationMs
                  : pass.startedAt
                    ? Date.now() - new Date(pass.startedAt).getTime()
                    : 0;
              return (
                <div key={pass.name} className="flex items-center gap-2 text-xs">
                  <Dot color={pass.status === "running" ? "#60a5fa" : "#6b6b74"} />
                  <span className="truncate text-txt-mid">{pass.title}</span>
                  <span className="ml-auto shrink-0 font-mono tabular-nums text-txt-lo">
                    {pass.status === "running" ? formatDuration(elapsed) : "queued"}
                  </span>
                </div>
              );
            })}
          </div>
        </div>
      </div>
    );
  }
  return (
    <div className="flex h-full items-center justify-center overflow-y-auto p-6">
      <div className="w-full max-w-md rounded-lg border border-ink-700 bg-ink-900 p-5 text-center">
        <IconShieldAlert size={22} className="mx-auto text-txt-lo" />
        <h2 className="mt-2 text-base font-semibold text-txt-hi">No material blast radius</h2>
        <p className="mt-1.5 text-sm leading-relaxed text-txt-lo">
          The available evidence did not establish a larger impact path beyond the changed ranges.
          Generate layer + findings JSON to map upstream, downstream, and potentially impacted
          components.
        </p>
        <code className="mt-3 block rounded-md border border-ink-700 bg-ink-850 px-2.5 py-1.5 font-mono text-xs text-txt-mid">
          letsreview layers &lt;repo&gt;
        </code>
      </div>
    </div>
  );
}

function LegendFooter() {
  return (
    <div className="flex shrink-0 flex-wrap items-center gap-x-4 gap-y-1 border-t border-ink-700 bg-ink-900 py-2 pl-4 pr-24 text-xs text-txt-lo xl:px-6">
      {FILTER_ORDER.map((kind) => (
        <span key={kind} className="inline-flex items-center gap-1.5">
          <span
            aria-hidden
            className="inline-block h-0.5 w-4 rounded"
            style={{ background: IMPACT_COLOR[kind] }}
          />
          {IMPACT_LABEL[kind]}
        </span>
      ))}
      <span className="hidden sm:inline">
        Select a component or relationship to inspect it.
      </span>
    </div>
  );
}

export function BlastRadiusPage() {
  const { projectID } = useRoute();
  const entry = useStack();
  const isWide = useIsWide();
  const ready = entry.status === "ready";
  const stack = ready ? entry.stack : null;

  const [selection, setSelection] = useState<BlastSelection>(null);
  const [securityMode, setSecurityMode] = useState(false);
  const [view, setView] = useState<"graph" | "list">(() =>
    window.matchMedia("(max-width: 639px)").matches ? "list" : "graph",
  );
  const [query, setQuery] = useState("");
  const [kindFilter, setKindFilter] = useState<Set<BlastImpact>>(
    () => new Set(IMPACT_ORDER),
  );
  const [mobileTab, setMobileTab] = useState<"map" | "context">("map");
  const [focusNodeId, setFocusNodeId] = useState<string | null>(null);
  const [focusNonce, setFocusNonce] = useState(0);

  const blastNodes = stack?.blastNodes ?? NO_NODES;
  const blastEdges = stack?.blastEdges ?? NO_EDGES;
  const securityConcerns = stack?.securityConcerns ?? NO_CONCERNS;
  const layers = stack?.layers ?? NO_LAYERS;

  const layersById = useMemo(() => {
    const map = new Map<number, Layer>();
    for (const layer of layers) map.set(layer.id, layer);
    return map;
  }, [layers]);

  const counts = useMemo(() => impactCounts(blastNodes), [blastNodes]);
  const risk = useMemo(
    () => overallRisk(securityConcerns, blastNodes),
    [securityConcerns, blastNodes],
  );

  const visibleNodes = useMemo(
    () => filterBlastNodes(blastNodes, kindFilter, query),
    [blastNodes, kindFilter, query],
  );
  const visibleIds = useMemo(
    () => new Set(visibleNodes.map((node) => node.id)),
    [visibleNodes],
  );
  const visibleEdges = useMemo(
    () => visibleBlastEdges(blastEdges, visibleIds),
    [blastEdges, visibleIds],
  );

  const activeFinding = selection?.kind === "finding" ? selection.id : null;
  const highlight = useMemo(
    () => computeHighlight(blastNodes, blastEdges, { securityMode, activeFinding }),
    [blastNodes, blastEdges, securityMode, activeFinding],
  );

  // Drop a selection that the current filters or a refreshed stack hid.
  useEffect(() => {
    if (!selection) return;
    if (selection.kind === "node") {
      if (!visibleIds.has(selection.id)) setSelection(null);
    } else if (selection.kind === "edge") {
      const edge = blastEdges[selection.index];
      if (!edge || !visibleIds.has(edge.from) || !visibleIds.has(edge.to)) {
        setSelection(null);
      }
    } else if (!securityConcerns.some((concern) => concern.id === selection.id)) {
      setSelection(null);
    }
  }, [selection, visibleIds, blastEdges, securityConcerns]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") setSelection(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  if (!ready || !stack) {
    if (entry.status === "error") {
      return (
        <div className="flex h-full items-center justify-center p-6">
          <p className="max-w-sm text-center text-sm leading-relaxed text-txt-lo">
            Could not load the blast radius — is the letsreview server running?
          </p>
        </div>
      );
    }
    return (
      <div
        role="status"
        className="flex h-full items-center justify-center gap-2 p-6 text-sm text-txt-lo"
      >
        <IconSpinner size={14} className="text-acc-blue" />
        Loading blast radius…
      </div>
    );
  }

  const filtered =
    kindFilter.size !== IMPACT_ORDER.length || query.trim().length > 0;
  const noMatch = blastNodes.length > 0 && visibleNodes.length === 0;

  function focusMapOnNode(id: string) {
    setFocusNodeId(id);
    setFocusNonce((nonce) => nonce + 1);
  }

  function selectNodeFromMap(id: string) {
    if (selection?.kind === "node" && selection.id === id) {
      setSelection(null);
      return;
    }
    setSelection({ kind: "node", id });
    if (!isWide) setMobileTab("context");
  }

  function selectEdgeFromMap(index: number) {
    if (selection?.kind === "edge" && selection.index === index) {
      setSelection(null);
      return;
    }
    setSelection({ kind: "edge", index });
    if (!isWide) setMobileTab("context");
  }

  function selectNodeDirect(id: string) {
    setSelection({ kind: "node", id });
  }

  function selectEdgeDirect(index: number) {
    setSelection({ kind: "edge", index });
  }

  function selectFinding(id: string) {
    setSelection({ kind: "finding", id });
    setSecurityMode(true);
  }

  function pickFromList(id: string) {
    setSelection({ kind: "node", id });
    if (isWide) {
      setView("graph");
      focusMapOnNode(id);
    } else {
      setMobileTab("context");
    }
  }

  function toggleSecurityMode() {
    const next = !securityMode;
    setSecurityMode(next);
    if (!next && selection?.kind === "finding") setSelection(null);
  }

  function toggleAllSecurity() {
    const allActive = securityMode && selection?.kind !== "finding";
    if (allActive) {
      setSecurityMode(false);
      return;
    }
    setSecurityMode(true);
    if (selection?.kind === "finding") setSelection(null);
  }

  function toggleKind(kind: BlastImpact) {
    setKindFilter((prev) => {
      const next = new Set(prev);
      if (next.has(kind)) next.delete(kind);
      else next.add(kind);
      return next;
    });
  }

  function resetFilters() {
    setKindFilter(new Set(IMPACT_ORDER));
    setQuery("");
  }

  function openLayer(layerId?: number) {
    if (layerId == null) return;
    navigate(routeToHash({ name: "layer", layerId, projectID }));
  }

  function showSelectionOnMap() {
    setMobileTab("map");
    setView("graph");
    if (selection?.kind === "node") {
      focusMapOnNode(selection.id);
    } else if (selection?.kind === "edge") {
      const edge = blastEdges[selection.index];
      if (edge) focusMapOnNode(edge.from);
    }
  }

  const mapBody =
    blastNodes.length === 0 ? (
      <EmptyGraphState />
    ) : noMatch ? (
      <div className="flex h-full items-center justify-center overflow-y-auto p-6">
        <div className="w-full max-w-sm rounded-lg border border-ink-700 bg-ink-900 p-5 text-center">
          <IconSearch size={20} className="mx-auto text-txt-lo" />
          <h2 className="mt-2 text-sm font-medium text-txt-hi">No components match</h2>
          <p className="mt-1 text-sm leading-relaxed text-txt-lo">
            Adjust the impact filters or clear the search to see the graph.
          </p>
          <button
            type="button"
            onClick={resetFilters}
            className="focus-ring mt-3 inline-flex min-h-11 items-center rounded-md border border-ink-500 px-3 text-sm text-txt-mid hover:bg-ink-800 hover:text-txt-hi xl:min-h-9"
          >
            Reset filters
          </button>
        </div>
      </div>
    ) : view === "graph" ? (
      <BlastGraph
        nodes={visibleNodes}
        edges={visibleEdges}
        selection={selection}
        highlight={highlight}
        onSelectNode={selectNodeFromMap}
        onSelectEdge={selectEdgeFromMap}
        onPaneClick={() => setSelection(null)}
        focusNodeId={focusNodeId}
        focusNonce={focusNonce}
      />
    ) : (
      <BlastList
        nodes={visibleNodes}
        selectedNodeId={selection?.kind === "node" ? selection.id : null}
        onPick={pickFromList}
      />
    );

  const contextPanel = (
    <BlastContext
      concerns={securityConcerns}
      selected={selection}
      securityMode={securityMode}
      nodes={blastNodes}
      edges={blastEdges}
      layersById={layersById}
      showMapAction={!isWide}
      onSelectNode={selectNodeDirect}
      onSelectEdge={selectEdgeDirect}
      onSelectFinding={selectFinding}
      onClearSelection={() => setSelection(null)}
      onToggleAllSecurity={toggleAllSecurity}
      onOpenLayer={openLayer}
      onShowOnMap={showSelectionOnMap}
    />
  );

  const hasNodes = blastNodes.length > 0;
  const hasVisibleNodes = hasNodes && visibleNodes.length > 0;
  const contextTabLabel = selection
    ? "Details"
    : securityConcerns.length > 0
      ? `Findings (${securityConcerns.length})`
      : "Findings";

  return (
    <div className="flex h-full min-h-0 w-full flex-col bg-ink-950 text-txt-hi">
      <header className="shrink-0 border-b border-ink-700 bg-ink-900 px-4 py-2 sm:py-3 xl:px-6">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-[19px] font-semibold leading-tight text-txt-hi">
                Security blast radius
              </h1>
              <Chip tone={risk.tone}>{risk.label}</Chip>
            </div>
            <p className="mt-1 hidden max-w-2xl text-sm leading-relaxed text-txt-lo sm:block">
              Trace what the change reaches: upstream dependencies, downstream consumers, and files
              it may impact.
            </p>
          </div>
          {hasNodes ? (
            <div className="flex flex-wrap items-center gap-2">
              {securityConcerns.length > 0 ? (
                <button
                  type="button"
                  aria-pressed={securityMode}
                  onClick={toggleSecurityMode}
                  title="Highlight components and relationships tied to security findings"
                  className={`focus-ring inline-flex min-h-9 items-center gap-1.5 rounded-md border px-3 text-sm xl:min-h-8 ${
                    securityMode
                      ? "border-acc-blue/50 bg-acc-blue/10 text-acc-blue"
                      : "border-ink-500 text-txt-mid hover:bg-ink-800 hover:text-txt-hi"
                  }`}
                >
                  <IconShield size={14} />
                  Security paths
                  <span className="font-mono text-xs tabular-nums">
                    {securityConcerns.length}
                  </span>
                </button>
              ) : null}
              <div
                role="group"
                aria-label="Blast radius view"
                className="flex overflow-hidden rounded-md border border-ink-500"
              >
                {(["graph", "list"] as const).map((option) => (
                  <button
                    key={option}
                    type="button"
                    aria-pressed={view === option}
                    onClick={() => setView(option)}
                    className={`min-h-8 px-3 text-sm capitalize focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-acc-blue ${
                      view === option
                        ? "bg-ink-700 text-txt-hi"
                        : "text-txt-mid hover:bg-ink-800"
                    }`}
                  >
                    {option}
                  </button>
                ))}
              </div>
            </div>
          ) : null}
        </div>

        {hasNodes ? (
          <div className="mt-2 flex min-w-0 flex-wrap items-center gap-1.5">
            <div className="flex min-w-[200px] flex-1 items-center gap-2 rounded-md border border-ink-600 bg-ink-950 px-2.5 focus-within:border-ink-500">
              <IconSearch size={14} className="shrink-0 text-txt-lo" />
              <label htmlFor="blast-search" className="sr-only">
                Filter components
              </label>
              <input
                id="blast-search"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="Filter components…"
                className="h-11 min-w-0 flex-1 bg-transparent text-base text-txt-hi outline-none placeholder:text-txt-lo xl:h-8 xl:text-sm"
              />
              {query ? (
                <button
                  type="button"
                  aria-label="Clear filter"
                  onClick={() => setQuery("")}
                  className="focus-ring flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-txt-lo hover:text-txt-hi xl:h-8 xl:w-8"
                >
                  <IconX size={14} />
                </button>
              ) : null}
            </div>
            <div
              role="group"
              aria-label="Filter by impact"
              className="flex min-w-0 max-w-full basis-full items-center gap-1.5 overflow-x-auto overscroll-x-contain [scrollbar-width:thin] xl:basis-auto"
            >
              {FILTER_ORDER.map((kind) => {
                const on = kindFilter.has(kind);
                const count = counts[kind];
                return (
                  <button
                    key={kind}
                    type="button"
                    aria-pressed={on}
                    disabled={count === 0}
                    onClick={() => toggleKind(kind)}
                    title={count === 0 ? `No ${IMPACT_LABEL[kind].toLowerCase()} components` : undefined}
                    className={`focus-ring inline-flex min-h-8 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md border px-2.5 text-xs focus-visible:outline-offset-[-2px] disabled:cursor-not-allowed disabled:opacity-50 ${
                      on
                        ? "border-ink-500 bg-ink-800 text-txt-hi"
                        : "border-ink-700 text-txt-lo hover:bg-ink-800"
                    }`}
                  >
                    <Dot color={IMPACT_COLOR[kind]} label={IMPACT_LABEL[kind]} />
                    <span>{IMPACT_LABEL[kind]}</span>
                    <span className="font-mono tabular-nums text-txt-lo">{count}</span>
                  </button>
                );
              })}
            </div>
            {filtered ? (
              <button
                type="button"
                onClick={resetFilters}
                className="focus-ring inline-flex min-h-8 items-center rounded-md px-2 text-xs text-acc-blue hover:bg-ink-800"
              >
                Reset filters
              </button>
            ) : null}
          </div>
        ) : null}
      </header>

      {isWide ? (
        <div className="flex min-h-0 flex-1">
          <aside className="flex w-[304px] shrink-0 flex-col border-r border-ink-700 bg-ink-900">
            {contextPanel}
          </aside>
          <section className="flex min-h-0 min-w-0 flex-1 flex-col bg-ink-950">
            <div className="relative min-h-0 flex-1 overflow-hidden">{mapBody}</div>
            {hasVisibleNodes ? <LegendFooter /> : null}
          </section>
        </div>
      ) : (
        <div className="flex min-h-0 flex-1 flex-col">
          <div
            role="group"
            aria-label="Blast radius sections"
            className="flex shrink-0 items-center gap-1 border-b border-ink-700 bg-ink-900 p-1.5"
          >
            <button
              type="button"
              aria-pressed={mobileTab === "map"}
              onClick={() => setMobileTab("map")}
              className={`min-h-9 rounded-md px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-acc-blue ${
                mobileTab === "map"
                  ? "bg-ink-700 text-txt-hi"
                  : "text-txt-mid hover:bg-ink-800"
              }`}
            >
              Map
            </button>
            <button
              type="button"
              aria-pressed={mobileTab === "context"}
              onClick={() => setMobileTab("context")}
              className={`min-h-9 rounded-md px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-acc-blue ${
                mobileTab === "context"
                  ? "bg-ink-700 text-txt-hi"
                  : "text-txt-mid hover:bg-ink-800"
              }`}
            >
              {contextTabLabel}
            </button>
          </div>
          {mobileTab === "map" ? (
            <div className="flex min-h-0 flex-1 flex-col bg-ink-950">
              <div className="relative min-h-0 flex-1 overflow-hidden">{mapBody}</div>
              {hasVisibleNodes ? <LegendFooter /> : null}
            </div>
          ) : (
            <div className="min-h-0 flex-1 overflow-hidden bg-ink-900">{contextPanel}</div>
          )}
        </div>
      )}
    </div>
  );
}
