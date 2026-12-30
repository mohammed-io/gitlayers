import { appLocation } from "../lib/location";
import { scrollBehavior } from "../lib/scroll";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { useStack } from "../lib/api";
import { allChangedFiles, useStackFiles } from "../lib/layer-api";
import { navigate, useRoute } from "../router";
import { routeToHash, type Layer, type ReviewFinding } from "../types";
import { openComposer } from "../lib/feedback";
import { setFileCollapsed, setUi, useUi } from "../store";
import { useProjectID } from "../lib/query";
import { bigDiffFiles } from "../components/canvas/bigdiff";
import { scrollToCanvasLine } from "../components/canvas/DiffCanvas";
import {
  clearSelection,
  getSelection,
  rowAt,
  rowIndexOf,
  setCanvasFileOrder,
  setSelection,
  step,
} from "../components/canvas/selection";
import { FileCard } from "./layer/DiffViewer";
import SummariesRail from "./layer/SummariesRail";
import FilesToolbar from "./files/FilesToolbar";
import FileRiskMeta from "./files/FileRiskMeta";
import MechanicalGroupHeader from "./files/MechanicalGroupHeader";
import {
  applyFilters,
  buildReviewPlan,
  navigationFiles,
  renderedFiles,
  type PlannedFile,
  type RiskFilter,
} from "./files/reviewPlan";
import { loadResume, pickAnchor, saveResume } from "./files/reviewResume";

const EMPTY_LAYERS: Layer[] = [];
const EMPTY_FINDINGS: ReviewFinding[] = [];

/**
 * Renders children only when the wrapper nears the viewport, culling far
 * cards to a fixed-height placeholder so a 350-file diff never mounts tens of
 * thousands of diff rows at once. The placeholder keeps the scrollbar honest
 * while the card is away; internal card state resets on cull (like GitHub).
 */
function LazyMount({ children, estimate }: { children: ReactNode; estimate: number }) {
  const wrapRef = useRef<HTMLDivElement | null>(null);
  const innerRef = useRef<HTMLDivElement | null>(null);
  const [near, setNear] = useState(false);
  const [height, setHeight] = useState(estimate);

  useEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const io = new IntersectionObserver(
      (entries) => {
        for (const e of entries) {
          if (e.isIntersecting) {
            setNear(true);
          } else {
            setHeight(innerRef.current ? innerRef.current.offsetHeight : estimate);
            setNear(false);
          }
        }
      },
      { rootMargin: "1200px 0px" },
    );
    io.observe(el);
    return () => io.disconnect();
  }, [estimate]);

  return (
    <div ref={wrapRef} style={near ? undefined : { height }}>
      {near ? <div ref={innerRef}>{children}</div> : null}
    </div>
  );
}

function useIsNarrow() {
  const [narrow, setNarrow] = useState(
    () => window.matchMedia("(max-width: 1023px)").matches,
  );
  useEffect(() => {
    const mq = window.matchMedia("(max-width: 1023px)");
    const onChange = () => setNarrow(mq.matches);
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, []);
  return narrow;
}

function FileEntry({
  planned,
  index,
  register,
}: {
  planned: PlannedFile;
  index: number;
  register: (path: string, el: HTMLDivElement | null) => void;
}) {
  const path = planned.file.path;
  return (
    <div className="flex flex-col gap-1.5">
      <FileRiskMeta planned={planned} />
      <div
        ref={(el) => register(path, el)}
        data-lr-file-path={path}
        className="scroll-mt-3"
      >
        <LazyMount estimate={(planned.file.added + planned.file.deleted) * 19 + 90}>
          <FileCard file={planned.file} target={false} index={index} />
        </LazyMount>
      </div>
    </div>
  );
}

// The files view is one continuous, virtualized scroll of every changed file
// (all lines, like GitHub's Files-changed tab), ordered by heuristic risk
// signals with mechanical changes folded into an explicit expand group.
// Clicking a diff line comments on it; the toolbar filters and navigates.
export default function FilesPage({ file: fileProp }: { file?: string } = {}) {
  const route = useRoute();
  const projectID = useProjectID() ?? "";
  // The selection store is global: a cursor from another project must not
  // point at a same-named file here.
  useEffect(() => {
    clearSelection();
  }, [projectID]);
  const target = fileProp ?? (route.name === "files" ? route.file : undefined);
  const projectKey = route.projectID ?? "demo";

  const stackEntry = useStack();
  const layers = stackEntry.status === "ready" ? stackEntry.stack.layers : EMPTY_LAYERS;
  const findings =
    stackEntry.status === "ready" ? stackEntry.stack.findings : EMPTY_FINDINGS;
  // Full diffs, bulk-loaded once — never per file. Until it lands, cards
  // render from the overview metadata (headers immediately, diffs fill in).
  const bulkEntry = useStackFiles(true);
  const bulkFiles = bulkEntry.status === "ready" ? bulkEntry.files : null;
  // Dev fixture: ?bigdiff in the hash replaces the server file list with a
  // synthetic 50k-row diff so canvas scroll/perf is testable standalone.
  const synthetic = useMemo(() => bigDiffFiles(), []);
  const files = useMemo(() => {
    if (synthetic) return synthetic;
    if (bulkFiles) {
      const titleOf = new Map<string, string>();
      for (const l of layers) for (const f of l.files) titleOf.set(f.path, l.title);
      return bulkFiles
        .map((f) => ({ ...f, layerTitle: titleOf.get(f.path) ?? "" }))
        .sort((a, b) => a.path.localeCompare(b.path));
    }
    return allChangedFiles(layers);
  }, [synthetic, bulkFiles, layers]);

  const plan = useMemo(() => buildReviewPlan(files, findings), [files, findings]);
  const plannedByPath = useMemo(
    () => new Map(plan.ordered.map((p) => [p.file.path, p])),
    [plan],
  );

  const [query, setQuery] = useState("");
  const [risk, setRisk] = useState<RiskFilter>("all");
  const [mechanicalOpen, setMechanicalOpen] = useState(false);
  const [activePath, setActivePath] = useState<string | null>(null);
  const [selectedHunkKey, setSelectedHunkKey] = useState<string | null>(null);

  const filtered = useMemo(() => applyFilters(plan, query, risk), [plan, query, risk]);
  const navFiles = useMemo(() => navigationFiles(filtered), [filtered]);
  const summaryFiles = useMemo(() => navFiles.map((p) => p.file), [navFiles]);
  const navIndex = useMemo(
    () => new Map(navFiles.map((p, i) => [p.file.path, i])),
    [navFiles],
  );
  const mountFiles = useMemo(
    () => renderedFiles(filtered, mechanicalOpen),
    [filtered, mechanicalOpen],
  );
  const renderedPaths = useMemo(
    () => mountFiles.map((p) => p.file.path),
    [mountFiles],
  );
  const renderedPathSet = useMemo(() => new Set(renderedPaths), [renderedPaths]);
  const targetRendered = !!target && renderedPathSet.has(target);

  const resolvedActivePath =
    activePath && navFiles.some((p) => p.file.path === activePath)
      ? activePath
      : (navFiles[0]?.file.path ?? null);
  const activeNavIndex = resolvedActivePath
    ? navFiles.findIndex((p) => p.file.path === resolvedActivePath)
    : -1;

  // ---------- scroll + resume refs ----------
  const scrollContainerRef = useRef<HTMLDivElement | null>(null);
  const wrappers = useRef(new Map<string, HTMLDivElement>());
  const registerWrapper = useCallback((path: string, el: HTMLDivElement | null) => {
    if (el) wrappers.current.set(path, el);
    else wrappers.current.delete(path);
  }, []);
  const renderedOrderRef = useRef<string[]>([]);
  const projectKeyRef = useRef(projectKey);
  const snapshotRef = useRef<{
    key: string;
    point: { file: string; offset: number };
  } | null>(null);
  const restoredRef = useRef(false);
  const resumeLoadedRef = useRef(false);
  const pendingResumeRef = useRef<{ file: string; offset: number } | null>(null);
  const targetRevealedRef = useRef<string | null>(null);
  const prevProjectRef = useRef(projectKey);

  useEffect(() => {
    projectKeyRef.current = projectKey;
  }, [projectKey]);

  // Switching projects resets view-local filters and resumes the new
  // project's own saved position.
  useEffect(() => {
    if (prevProjectRef.current === projectKey) return;
    prevProjectRef.current = projectKey;
    const snap = snapshotRef.current;
    if (snap && restoredRef.current) saveResume(snap.key, snap.point);
    snapshotRef.current = null;
    pendingResumeRef.current = null;
    resumeLoadedRef.current = false;
    restoredRef.current = false;
    targetRevealedRef.current = null;
    setQuery("");
    setRisk("all");
    setMechanicalOpen(false);
    setActivePath(null);
    setSelectedHunkKey(null);
    const container = scrollContainerRef.current;
    if (container) container.scrollTop = 0;
  }, [projectKey]);

  // Publish the card display order so keyboard navigation (selection store)
  // walks the files top to bottom; unmounted cards are skipped by the
  // registry, matching the old DOM-only behavior.
  useEffect(() => {
    renderedOrderRef.current = renderedPaths;
    setCanvasFileOrder(renderedPaths);
  }, [renderedPaths]);

  // Per-project resume: track the topmost visible card + offset, debounce
  // saves, and flush on navigation away / page hide.
  useEffect(() => {
    const container = scrollContainerRef.current;
    if (!container) return;
    let raf = 0;
    let saveTimer = 0;
    const persist = () => {
      const snap = snapshotRef.current;
      if (!snap || !restoredRef.current) return;
      saveResume(snap.key, snap.point);
    };
    const measure = () => {
      raf = 0;
      const order = renderedOrderRef.current;
      if (!restoredRef.current || order.length === 0) return;
      const containerTop = container.getBoundingClientRect().top;
      const scrollTop = container.scrollTop;
      const cards: Array<{ file: string; top: number }> = [];
      for (const path of order) {
        const el = wrappers.current.get(path);
        if (!el) continue;
        cards.push({
          file: path,
          top: el.getBoundingClientRect().top - containerTop + scrollTop,
        });
      }
      const anchor = pickAnchor(cards, scrollTop);
      if (!anchor) return;
      setActivePath((prev) => (prev === anchor.file ? prev : anchor.file));
      snapshotRef.current = { key: projectKeyRef.current, point: anchor };
      if (saveTimer) window.clearTimeout(saveTimer);
      saveTimer = window.setTimeout(() => {
        saveTimer = 0;
        persist();
      }, 150);
    };
    const onScroll = () => {
      if (!raf) raf = window.requestAnimationFrame(measure);
    };
    const onPageHide = () => {
      if (saveTimer) {
        window.clearTimeout(saveTimer);
        saveTimer = 0;
      }
      persist();
    };
    container.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("pagehide", onPageHide);
    return () => {
      container.removeEventListener("scroll", onScroll);
      window.removeEventListener("pagehide", onPageHide);
      if (raf) window.cancelAnimationFrame(raf);
      if (saveTimer) window.clearTimeout(saveTimer);
      persist();
    };
  }, []);

  // Routed file navigation always reveals its card: clear a hiding filter,
  // expand the mechanical group when needed, and let the card scroll.
  useEffect(() => {
    if (!target) {
      targetRevealedRef.current = null;
      return;
    }
    const planned = plannedByPath.get(target);
    if (!planned) return;
    if (targetRevealedRef.current === target) return;
    targetRevealedRef.current = target;
    pendingResumeRef.current = null;
    resumeLoadedRef.current = true;
    restoredRef.current = true;
    if (query) setQuery("");
    if (risk !== "all") setRisk("all");
    if (planned.mechanical) setMechanicalOpen(true);
    setActivePath(target);
  }, [target, plannedByPath, query, risk]);

  const bulkSettled = !route.projectID || bulkEntry.status !== "loading";
  const dataSettled =
    !!synthetic || (stackEntry.status !== "loading" && bulkSettled);

  // Jump to the routed file: scroll immediately, then re-anchor as the card's
  // real content mounts and placeholder heights above it settle.
  useEffect(() => {
    if (!target || !targetRendered) return;
    const scroll = () => {
      wrappers.current.get(target)?.scrollIntoView({ block: "start", behavior: scrollBehavior() });
    };
    scroll();
    const t1 = window.setTimeout(scroll, 150);
    const t2 = window.setTimeout(scroll, 400);
    return () => {
      window.clearTimeout(t1);
      window.clearTimeout(t2);
    };
  }, [target, targetRendered, dataSettled]);

  // With ?line=N (finding navigation, QALAMIO-73): once the card's canvas
  // registers, center that row and flash it. The card effect above keeps the
  // card itself in view while lazy mounts settle. Retries cover the gap
  // until the canvas mounts; giving up silently just leaves the card-top
  // view — the line may be in a collapsed range with no row to show.
  const routeLine = route.name === "files" ? route.line : undefined;
  useEffect(() => {
    if (!target || !routeLine || !targetRendered) return;
    let tries = 0;
    let timer: number | undefined;
    const jump = () => {
      if (scrollToCanvasLine(target, routeLine, "center")) return;
      if (tries++ < 24) timer = window.setTimeout(jump, 250);
    };
    // After the card effect above has made its last scroll (400ms), or it
    // would pull the view back to the top of the file.
    timer = window.setTimeout(jump, 500);
    return () => window.clearTimeout(timer);
  }, [target, routeLine, targetRendered, dataSettled]);

  // Restore the project's last scroll position when landing on the files
  // list without an explicit target file.
  useEffect(() => {
    if (target) {
      pendingResumeRef.current = null;
      resumeLoadedRef.current = true;
      restoredRef.current = true;
      return;
    }
    if (!dataSettled || resumeLoadedRef.current) return;
    resumeLoadedRef.current = true;
    const saved = loadResume(projectKey);
    if (!saved) {
      restoredRef.current = true;
      return;
    }
    const planned = plannedByPath.get(saved.file);
    if (!planned) {
      restoredRef.current = true;
      return;
    }
    if (planned.mechanical) setMechanicalOpen(true);
    pendingResumeRef.current = saved;
  }, [target, dataSettled, plannedByPath, projectKey]);

  useEffect(() => {
    const pending = pendingResumeRef.current;
    if (!pending || target) return;
    if (!renderedPathSet.has(pending.file)) return;
    const container = scrollContainerRef.current;
    const el = wrappers.current.get(pending.file);
    if (!container || !el) return;
    const containerTop = container.getBoundingClientRect().top;
    const cardTop =
      el.getBoundingClientRect().top - containerTop + container.scrollTop;
    container.scrollTop = Math.max(0, cardTop + pending.offset);
    pendingResumeRef.current = null;
    restoredRef.current = true;
    setActivePath(pending.file);
  }, [target, renderedPathSet]);

  // ---------- file navigation ----------
  const jumpTo = useCallback(
    (path: string) => {
      const planned = plannedByPath.get(path);
      if (planned?.mechanical) setMechanicalOpen(true);
      setActivePath(path);
      setSelectedHunkKey(null);
      const hash = routeToHash({
        name: "files",
        file: path,
        projectID: route.projectID,
      });
      if (target === path || appLocation() === hash) {
        wrappers.current.get(path)?.scrollIntoView({ block: "start", behavior: scrollBehavior() });
        return;
      }
      navigate(hash);
    },
    [plannedByPath, route.projectID, target],
  );

  const jumpToHunk = (entry: {
    key?: string;
    filePath: string;
    start: number;
  }) => {
    const planned = plannedByPath.get(entry.filePath);
    if (planned?.mechanical) setMechanicalOpen(true);
    if (!renderedPathSet.has(entry.filePath)) {
      if (query) setQuery("");
      if (risk !== "all") setRisk("all");
    }
    setActivePath(entry.filePath);
    setSelectedHunkKey(entry.key ?? null);
    const hash = routeToHash({
      name: "files",
      file: entry.filePath,
      line: entry.start,
      projectID: route.projectID,
    });
    if (appLocation() === hash) {
      wrappers.current.get(entry.filePath)?.scrollIntoView({ block: "start", behavior: scrollBehavior() });
      scrollToCanvasLine(entry.filePath, entry.start, "center");
      return;
    }
    navigate(hash);
  };

  const goPrev = () => {
    if (activeNavIndex > 0) jumpTo(navFiles[activeNavIndex - 1].file.path);
  };
  const goNext = () => {
    if (activeNavIndex >= 0 && activeNavIndex < navFiles.length - 1) {
      jumpTo(navFiles[activeNavIndex + 1].file.path);
    }
  };

  const toggleMechanical = () => {
    const next = !mechanicalOpen;
    setMechanicalOpen(next);
    if (!next && activePath && plannedByPath.get(activePath)?.mechanical) {
      setActivePath(null);
    }
  };

  // ---------- mobile drawer for the peripheral summaries rail ----------
  const isNarrow = useIsNarrow();
  const ui = useUi();
  const [mobileRailOpen, setMobileRailOpen] = useState(false);
  useEffect(() => {
    if (!isNarrow) setMobileRailOpen(false);
  }, [isNarrow]);
  useEffect(() => {
    if (isNarrow && mobileRailOpen && !ui.summariesRailOpen) {
      setMobileRailOpen(false);
    }
  }, [isNarrow, mobileRailOpen, ui.summariesRailOpen]);
  useEffect(() => {
    if (!isNarrow || !mobileRailOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setMobileRailOpen(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [isNarrow, mobileRailOpen]);
  const openMobileRail = () => {
    if (!ui.summariesRailOpen) setUi({ summariesRailOpen: true });
    setMobileRailOpen(true);
  };

  // Vim-style keyboard navigation over the canvas rows: j/k or arrows move
  // the cursor (skipping collapsed bars, crossing files in display order),
  // shift+move extends a range the canvases tint across their whole row
  // model — including rows outside the painted window —, c/Enter comments
  // the cursor (or the selection), h/l collapse/expand the cursor's file,
  // Escape clears the range. Cursor + anchor live in the selection store;
  // the canvases paint the tints and scroll target rows via the jump
  // registry.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      if (t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.isContentEditable)) return;
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      const sel = getSelection();
      switch (e.key) {
        case "j":
        case "ArrowDown":
        case "k":
        case "ArrowUp": {
          const dir = e.key === "j" || e.key === "ArrowDown" ? 1 : -1;
          const next = step(sel.cursor, dir);
          if (!next) return;
          e.preventDefault();
          // Shift extends from the previous cursor; plain moves collapse
          // the range onto the new cursor.
          const anchor = e.shiftKey
            ? sel.anchor ?? sel.cursor ?? step(next, (-dir as 1 | -1)) ?? next
            : next;
          setSelection(next, anchor);
          scrollToCanvasLine(next.file, next.line, "nearest");
          return;
        }
        case "h":
        case "l": {
          if (!sel.cursor) return;
          e.preventDefault();
          setFileCollapsed(projectID, sel.cursor.file, e.key === "h");
          return;
        }
        case "c":
        case "Enter": {
          const cur = sel.cursor;
          const row = cur ? rowAt(cur) : null;
          if (!cur || !row || (row.kind !== "add" && row.kind !== "del")) return;
          const kind = row.kind;
          let endLine = cur.line;
          const a = sel.anchor;
          if (a && a.file === cur.file) {
            // Far end of the selection (same file): comment the whole range.
            const ai = rowIndexOf(cur.file, a);
            const ci = rowIndexOf(cur.file, cur);
            if (ai >= 0 && ci >= 0 && ai !== ci) {
              endLine = (ai > ci ? a : cur).line;
            }
          }
          openComposer(cur.file, cur.line, false, kind, Math.max(cur.line, endLine));
          e.preventDefault();
          return;
        }
        case "Escape":
          clearSelection();
          return;
        default:
          return;
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [projectID]);

  const noFiles = files.length === 0;
  const noMatches = !noFiles && navFiles.length === 0;

  return (
    <div className="flex h-full min-w-0 flex-1 flex-row bg-[#0d0d0f]">
      <div className="flex h-full min-w-0 flex-1 flex-col">
        <FilesToolbar
          query={query}
          onQuery={setQuery}
          risk={risk}
          onRisk={setRisk}
          counts={filtered.counts}
          navFiles={navFiles}
          activePath={resolvedActivePath}
          onJump={jumpTo}
          onPrev={goPrev}
          onNext={goNext}
          isNarrow={isNarrow}
          onOpenSummaries={openMobileRail}
        />
        <div
          ref={scrollContainerRef}
          data-lr-files-scroll
          className="min-h-0 min-w-0 flex-1 overflow-y-auto"
        >
          <div className="mx-auto flex max-w-[1500px] flex-col gap-3 px-3 pt-3 pb-[30dvh] md:px-4 md:pt-4 md:pb-[40dvh]">
            {filtered.nonMechanical.map((p) => (
              <FileEntry
                key={p.file.path}
                planned={p}
                index={navIndex.get(p.file.path) ?? 0}
                register={registerWrapper}
              />
            ))}

            {filtered.mechanical ? (
              <section
                aria-label="Mechanical changes"
                className={`flex flex-col ${
                  mechanicalOpen && filtered.mechanical.files.length > 0
                    ? "gap-3"
                    : ""
                }`}
              >
                <MechanicalGroupHeader
                  group={filtered.mechanical}
                  open={mechanicalOpen}
                  onToggle={toggleMechanical}
                />
                <div
                  id="files-mechanical-files"
                  className={
                    mechanicalOpen ? "flex flex-col gap-3" : "hidden"
                  }
                >
                  {mechanicalOpen
                    ? filtered.mechanical.files.map((p) => (
                        <FileEntry
                          key={p.file.path}
                          planned={p}
                          index={navIndex.get(p.file.path) ?? 0}
                          register={registerWrapper}
                        />
                      ))
                    : null}
                </div>
              </section>
            ) : null}

            {noFiles ? (
              <div className="flex h-[60vh] flex-col items-center justify-center text-txt-faint">
                <div className="text-sm">No changed files in this review scope</div>
              </div>
            ) : null}
            {noMatches ? (
              <div className="flex h-[40vh] flex-col items-center justify-center gap-3 text-txt-faint">
                <div className="text-sm">No files match this filter</div>
                <button
                  type="button"
                  onClick={() => {
                    setQuery("");
                    setRisk("all");
                  }}
                  className="focus-ring flex h-11 items-center rounded-md border border-ink-500 px-3 text-xs text-txt-hi hover:bg-ink-800 md:h-8"
                >
                  Clear filter
                </button>
              </div>
            ) : null}
          </div>
        </div>
      </div>

      {!isNarrow ? (
        <SummariesRail
          files={summaryFiles}
          activeHunkKey={selectedHunkKey}
          onSelectHunk={jumpToHunk}
        />
      ) : null}

      {isNarrow && mobileRailOpen && ui.summariesRailOpen ? (
        <>
          <button
            type="button"
            aria-label="Close summaries"
            onClick={() => setMobileRailOpen(false)}
            className="fixed inset-0 z-[55] bg-black/50"
          />
          <div className="fixed inset-y-0 right-0 z-[65] flex w-[340px] max-w-[92vw] shadow-pop [&>aside]:!w-full">
            <SummariesRail
              files={summaryFiles}
              activeHunkKey={selectedHunkKey}
              onSelectHunk={jumpToHunk}
            />
          </div>
        </>
      ) : null}
    </div>
  );
}
