import { FoldButtons } from "./layer/FoldButtons";
import { onUserScroll, scrollBehavior } from "../lib/scroll";
import { useEffect, useMemo, useRef, useState } from "react";
import type { LayerFile } from "../types";
import { useLayer } from "../lib/layer-api";
import { navigate, useRoute } from "../router";
import { routeToHash } from "../types";
import { setUi, useUi } from "../store";
import {
  IconDiagram,
  IconFile,
  IconPanel,
  IconSpinner,
} from "../ui/icons";
import { DiffViewToggle } from "../components/DiffViewToggle";
import { quietControl, segment, segmentGroup } from "../ui/kit";
import { scrollToCanvasLine } from "../components/canvas/DiffCanvas";
import { EmptyPassHint, PipelineBanner, PreviousRunNotice } from "../components/PipelineStatus";
import { LayerDiagrams } from "./layer/LayerDiagrams";
import { FilesView } from "./layer/DiffViewer";
import { FilePager } from "./layer/FilePager";
import { SwipeReview } from "./layer/SwipeReview";
import { LayerExplanation } from "./layer/LayerExplanation";
import { pickHunkKey, type HunkEntry } from "./layer/review-hunks-model";
import SummariesRail from "./layer/SummariesRail";
import { useLayerHunkEntries } from "./layer/use-layer-hunks";

const EMPTY_FILES: LayerFile[] = [];

/** Below the lg breakpoint the right rail is an on-demand overlay drawer. */
function useIsNarrow(): boolean {
  const [narrow, setNarrow] = useState(
    () => typeof window !== "undefined" && window.matchMedia("(max-width: 1023px)").matches,
  );
  useEffect(() => {
    const mq = window.matchMedia("(max-width: 1023px)");
    const onChange = () => setNarrow(mq.matches);
    onChange();
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, []);
  return narrow;
}

// ---------- segmented Files/Diagrams toggle ----------

function Segmented({
  view,
  onChange,
  diagramCount,
}: {
  view: "files" | "diagrams";
  onChange: (v: "files" | "diagrams") => void;
  diagramCount: number;
}) {
  return (
    <div className={segmentGroup}>
      <button type="button" className={segment(view === "files")} onClick={() => onChange("files")}>
        <IconFile size={13} />
        Files
      </button>
      <button
        type="button"
        className={segment(view === "diagrams")}
        onClick={() => onChange("diagrams")}
      >
        <IconDiagram size={13} />
        Diagrams
      </button>
      {view === "diagrams" && (
        <span className="ml-1.5 self-center whitespace-nowrap rounded border border-ink-600 px-1.5 text-2xs text-txt-lo">
          {diagramCount} diagrams
        </span>
      )}
    </div>
  );
}

// ---------- layer page ----------

export default function LayerPage({ layerId }: { layerId: number }) {
  const ui = useUi();
  const route = useRoute();
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const isNarrow = useIsNarrow();
  const [explanationOpen, setExplanationOpen] = useState(true);
  const [activeHunkKey, setActiveHunkKey] = useState<string | null>(null);
  const [mobileRailOpen, setMobileRailOpen] = useState(false);

  const entry = useLayer(layerId);
  const layer = entry.status === "ready" ? entry.layer : undefined;
  const files = layer?.files ?? EMPTY_FILES;
  const hunkEntries = useLayerHunkEntries(layer?.id, files);
  // A chosen hunk stays chosen, whatever scrolls past, until the reader scrolls.
  const pinned = useRef(false);
  const activeHunk = useMemo(
    () => hunkEntries.find((e) => e.key === activeHunkKey) ?? hunkEntries[0] ?? null,
    [hunkEntries, activeHunkKey],
  );

  useEffect(() => {
    setExplanationOpen(true);
    pinned.current = false;
    setActiveHunkKey(null);
    setMobileRailOpen(false);
  }, [layerId]);

  useEffect(() => {
    if (!isNarrow) setMobileRailOpen(false);
  }, [isNarrow]);

  // Open the mobile drawer; on desktop the persisted rail state is enough.
  const openHunkRail = () => {
    setUi({ summariesRailOpen: true });
    if (isNarrow) setMobileRailOpen(true);
  };

  // Scroll-sync: active file (topmost under the sticky toolbar) + active hunk
  // (the canvas hit row at the viewport's center). The active hunk drives the
  // right-hand explanation rail, and choosing a hunk there scrolls here.
  useEffect(() => {
    if (ui.layerView === "diagrams" || entry.status !== "ready") return;
    const el = scrollRef.current;
    if (!el) return;
    let raf = 0;
    const measure = () => {
      raf = 0;
      if (pinned.current) return;
      const toolbarH =
        el.querySelector<HTMLElement>("[data-lr-toolbar]")?.offsetHeight ?? 48;
      const elRect = el.getBoundingClientRect();
      const line = elRect.top + toolbarH + 8;
      let current: number | null = null;
      el.querySelectorAll<HTMLElement>("[data-lr-file-index]").forEach((card) => {
        if (card.getBoundingClientRect().top <= line) {
          current = Number(card.dataset.lrFileIndex);
        }
      });

      const probe = elRect.top + elRect.height / 2;
      const rows = el.querySelectorAll<HTMLElement>("[data-kbd-file][data-kbd-line]");
      let rowFile: string | null = null;
      let rowLine = 0;
      let fallback: HTMLElement | null = null;
      let bestDistance = Infinity;
      let found = false;
      rows.forEach((row) => {
        const rect = row.getBoundingClientRect();
        if (rect.bottom <= elRect.top || rect.top >= elRect.bottom) return;
        if (rect.top <= probe && rect.bottom > probe) {
          rowFile = row.dataset.kbdFile ?? null;
          rowLine = Number(row.dataset.kbdLine ?? 0);
          found = true;
        } else if (!found) {
          const dist = Math.abs(rect.top - probe);
          if (dist < bestDistance) {
            bestDistance = dist;
            fallback = row;
          }
        }
      });
      if (!rowFile && fallback) {
        const f = fallback as HTMLElement | null;
        rowFile = f?.dataset.kbdFile ?? null;
        rowLine = Number(f?.dataset.kbdLine ?? 0);
      }

      let visibleFile = rowFile;
      if (!visibleFile && current != null) {
        visibleFile = files[current]?.path ?? null;
      }
      if (!visibleFile) return;
      const key = pickHunkKey(hunkEntries, visibleFile, rowLine);
      if (key) setActiveHunkKey((prev) => (prev === key ? prev : key));
    };
    const onScroll = () => {
      if (!raf) raf = requestAnimationFrame(measure);
    };
    el.addEventListener("scroll", onScroll, { passive: true });
    const unpin = onUserScroll(el, () => (pinned.current = false));
    measure();
    return () => {
      unpin();
      el.removeEventListener("scroll", onScroll);
      if (raf) cancelAnimationFrame(raf);
    };
  }, [ui.layerView, entry.status, files, hunkEntries]);

  // A link to a line lands on it once its file is drawn.
  const linked = route.name === "layer" && route.line ? { file: files[route.fileIndex ?? 0]?.path, line: route.line } : null;
  useEffect(() => {
    if (!linked?.file) return;
    let tries = 0;
    const timer = window.setInterval(() => {
      if (scrollToCanvasLine(linked.file!, linked.line, "center") || ++tries > 20) window.clearInterval(timer);
    }, 100);
    return () => window.clearInterval(timer);
  }, [linked?.file, linked?.line]);

  if (entry.status !== "ready" || !layer) {
    return (
      <div className="flex h-full min-w-0 flex-1 flex-col items-center justify-center gap-3 bg-[#0d0d0f]">
        {entry.status === "error" ? (
          <div className="text-sm text-txt-faint">Layer not found</div>
        ) : (
          <>
            <div className="flex items-center gap-2 rounded-full border border-ink-600 bg-ink-800 px-3 py-1.5 text-xs text-txt-mid">
              <IconSpinner size={13} />
              Loading layer diff
            </div>
            <div className="mt-2 w-full max-w-3xl space-y-2 px-6 opacity-60">
              {[72, 46, 58, 34].map((w, i) => (
                <div key={i} className="flex gap-2">
                  <div className="hatch h-5 rounded" style={{ width: `${w}%` }} />
                  <div
                    className="animate-shimmer rounded bg-diff-addBg"
                    style={{ width: `${100 - w - 12}%` }}
                  />
                </div>
              ))}
            </div>
          </>
        )}
      </div>
    );
  }

  const routeView = route.name === "layer" ? route.view : undefined;
  const view = routeView === "diagrams" ? "diagrams" : ui.layerView;
  const fileIndex = route.name === "layer" ? route.fileIndex : undefined;
  const count = layer.files.length;
  const cur = fileIndex != null ? Math.min(Math.max(fileIndex, 0), count - 1) : 0;

  const setView = (v: "files" | "diagrams") => {
    setUi({ layerView: v });
    navigate(
      routeToHash({
        name: "layer",
        layerId,
        view: v === "diagrams" ? "diagrams" : undefined,
        projectID: route.projectID,
      }),
    );
  };

  const gotoFile = (i: number) =>
    navigate(routeToHash({ name: "layer", layerId, fileIndex: i, projectID: route.projectID }));

  const jumpToHunk = (hunk: HunkEntry) => {
    pinned.current = true;
    setActiveHunkKey(hunk.key);
    if (view === "diagrams") return;
    // A link to one line (a finding) keeps it; a whole hunk lands on its change.
    const target = hunk.start === hunk.end ? hunk.start : (hunk.changed ?? hunk).start;
    const at =layer.files.findIndex((f) => f.path === hunk.filePath);
    if (at >= 0) navigate(routeToHash({ name: "layer", layerId, fileIndex: at, line: target, projectID: route.projectID }));
    const jumped = scrollToCanvasLine(hunk.filePath, target, "center");
    if (!jumped) {
      const index = layer.files.findIndex((f) => f.path === hunk.filePath);
      const target =
        index >= 0
          ? scrollRef.current?.querySelector<HTMLElement>(
              `[data-lr-file-index="${index}"]`,
            )
          : null;
      target?.scrollIntoView({ block: "start", behavior: scrollBehavior() });
    }
  };

  return (
    <div className="relative flex h-full min-w-0 flex-1 flex-row overflow-hidden bg-[#0d0d0f]">
      <div ref={scrollRef} className="cs-content-plane min-w-0 flex-1 overflow-y-auto">
        <LayerExplanation
          layer={layer}
          actions={<SwipeReview key={layer.id} layer={layer} />}
          entries={hunkEntries}
          expanded={explanationOpen}
          onToggle={() => setExplanationOpen((v) => !v)}
          onOpenHunk={jumpToHunk}
          showHumanReview={view === "files"}
        />

        {/* sticky toolbar */}
        <div
          data-lr-toolbar
          className="sticky top-0 z-30 flex flex-wrap items-center gap-2 border-b border-ink-700 bg-[#131316]/95 px-3 py-2 backdrop-blur sm:px-4"
        >
          <Segmented view={view} onChange={setView} diagramCount={layer.diagrams.length + (layer.screens ? 1 : 0)} />
          {view === "files" && <DiffViewToggle />}
          {view === "files" && count > 0 && (
            <FilePager files={layer.files} index={cur} onPick={gotoFile} />
          )}
          {view === "files" && <FoldButtons files={layer.files} />}
          {view === "files" && isNarrow ? (
            <button
              type="button"
              onClick={openHunkRail}
              className={quietControl}
            >
              <IconPanel size={14} />
              Hunks {hunkEntries.length}
            </button>
          ) : null}
        </div>

        {view === "diagrams" ? (
          <div className="pt-3 sm:pt-4">
            <div className="mx-3 mb-3 empty:hidden sm:mx-4">
              <PipelineBanner passName="diagrams" what="Diagrams" hasOwnAction />
            </div>
            <LayerDiagrams key={layer.id} layerID={layer.id} diagrams={layer.diagrams} screens={layer.screens} />
          </div>
        ) : (
          <>
            <div className="flex flex-col gap-2 px-3 pt-2 empty:hidden sm:px-4 [&>*]:mb-0">
            {layer.files.reduce((n, f) => n + (f.hunkSummaries?.length ?? 0), 0) === 0 &&
            hunkEntries.length === 0 ? (
              <EmptyPassHint passName="describe" what="per-line summaries" label="Generate summaries" />
            ) : null}
            {layer.findings === 0 ? (
              <EmptyPassHint passName="review" what="review findings" label="Generate findings" />
            ) : null}
            <PreviousRunNotice passName="layers" what="layers" />
            </div>
            <FilesView layer={layer} fileIndex={fileIndex} />
          </>
        )}
      </div>
      {view === "files" && (!isNarrow || (mobileRailOpen && ui.summariesRailOpen)) ? (
        <SummariesRail
          files={layer.files}
          layerId={layer.id}
          activeHunk={activeHunk}
          activeHunkKey={activeHunk?.key ?? null}
          onSelectHunk={jumpToHunk}
        />
      ) : null}
    </div>
  );
}
