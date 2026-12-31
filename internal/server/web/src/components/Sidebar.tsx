import { openSettings } from "../lib/settings-route";
import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type PointerEvent as ReactPointerEvent,
  type ReactNode,
} from "react";
import { navigate, useRoute } from "../router";
import { routeToHash } from "../types";
import { setUi, useUi, viewedForProject } from "../store";
import { useStack } from "../lib/api";
import { useProjectID } from "../lib/query";
import { allChangedFiles } from "../lib/layer-api";
import { unresolvedCount, useReview, useSessionStaleness } from "../lib/feedback";
import { StaleBadge } from "./StaleBadge";
import { GenerationHover, GenerationMark, LayerListStatus } from "./PipelineStatus";
import Brand from "./Brand";
import { HeaderActions } from "./Header";
import { PhoneButton } from "./PhoneShare";
import { Dot, IconBtn, Popover } from "../ui/kit";
import {
  IconCheck,
  IconChevronDown,
  IconChevronRight,
  IconClock,
  IconComment,
  IconFile,
  IconFlask,
  IconFolder,
  IconHome,
  IconLayers,
  IconPanel,
  IconPulse,
  IconSearch,
  IconX,
} from "../ui/icons";
import { ancestorFolders, type TreeNode } from "../pages/files/tree";
import {
  fileProgress,
  fileStatusLetter,
  filterLayers,
  findingLabel,
  layerCommentCount,
  layerProgress,
  sidebarFileTree,
  unresolvedByFile,
  type FileStatusLetter,
} from "./shell-model";

const MIN_W = 264; // logo, "Stale" and the panel button on one line
const MAX_W = 420;

/** Below this width the sidebar becomes a collapsible overlay drawer. */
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

function navRowCls(active: boolean) {
  return `flex h-8 items-center gap-3 rounded-md px-1 text-sm transition-colors focus-ring ${
    active ? "bg-ink-800 font-medium text-txt-hi" : "text-txt-mid hover:bg-ink-850 hover:text-txt-hi"
  }`;
}

function FilterIcon() {
  return (
    <svg
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      aria-hidden="true"
    >
      <path d="M4 7h16M4 12h10M4 17h6" />
    </svg>
  );
}

function SlidersIcon() {
  return (
    <svg
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      aria-hidden="true"
    >
      <path d="M4 6h9M17 6h3M4 12h3M11 12h9M4 18h11M19 18h1" />
      <circle cx="15" cy="6" r="2" />
      <circle cx="9" cy="12" r="2" />
      <circle cx="17" cy="18" r="2" />
    </svg>
  );
}

function MenuItem({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="block w-full rounded-lg px-2.5 py-1.5 text-left text-sm text-txt-mid hover:bg-ink-700 hover:text-txt-hi"
    >
      {label}
    </button>
  );
}

function SidebarTab({
  active,
  onClick,
  icon,
  label,
  badge,
  mark,
}: {
  active: boolean;
  onClick: () => void;
  icon: ReactNode;
  label: string;
  badge?: number;
  mark?: ReactNode;
}) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={active}
      onClick={onClick}
      className={`lr-sidebar-tab focus-ring relative flex h-9 items-center gap-1.5 px-1 text-sm transition-colors ${
        active ? "font-medium text-txt-hi" : "text-txt-mid hover:text-txt-hi"
      }`}
    >
      {icon}
      <span>{label}</span>
      {mark}
      {badge != null ? (
        <span className="ml-1 flex h-5 min-w-5 items-center justify-center rounded-full bg-[#30343b] px-1.5 text-xs font-medium tabular-nums text-txt-mid">
          {badge}
        </span>
      ) : null}
      {active ? (
        <span
          aria-hidden="true"
          className="absolute inset-x-0 bottom-0 h-0.5 rounded-full bg-[#ff916e]"
        />
      ) : null}
    </button>
  );
}

const STATUS_LETTER_CLASS: Record<Exclude<FileStatusLetter, null>, string> = {
  A: "text-[#70d6a6]",
  M: "text-[#efc16c]",
  R: "text-[#7dd3fc]",
  D: "text-[#ff9797]",
};

function TreeBranch({
  nodes,
  level,
  selectedPath,
  expanded,
  forceExpanded,
  commentCounts,
  onToggleFolder,
  onSelectFile,
}: {
  nodes: TreeNode[];
  level: number;
  selectedPath?: string;
  expanded: Record<string, boolean>;
  forceExpanded: boolean;
  commentCounts: Record<string, number>;
  onToggleFolder: (path: string) => void;
  onSelectFile: (path: string) => void;
}) {
  const indent = 4;
  return (
    <div
      role={level === 0 ? "tree" : "group"}
      aria-label={level === 0 ? "Changed files" : undefined}
      className="flex flex-col"
    >
      {nodes.map((node) => {
        if (node.kind === "folder") {
          const open = forceExpanded || expanded[node.path] !== false;
          return (
            <div key={node.path} role="treeitem" aria-expanded={open}>
              <button
                type="button"
                onClick={() => onToggleFolder(node.path)}
                style={{ paddingLeft: indent }}
                className="lr-tree-row focus-ring flex w-full items-center gap-2 rounded-md pr-2 text-left text-txt-mid transition-colors hover:bg-ink-850 hover:text-txt-hi"
              >
                <span className="flex h-4 w-4 shrink-0 items-center justify-center text-txt-lo">
                  {open ? <IconChevronDown size={14} /> : <IconChevronRight size={14} />}
                </span>
                <IconFolder
                  size={15}
                  fill="currentColor"
                  stroke="none"
                  className="shrink-0 text-[#88bdf5]"
                />
                <span className="min-w-0 flex-1 truncate text-[13.5px]">
                  {node.name}
                </span>
              </button>
              {open ? (
                <div
                  className="lr-tree-children"
                  style={{ marginLeft: 11, borderLeft: "1px solid #23252a" }}
                >
                  <TreeBranch
                    nodes={node.children}
                    level={level + 1}
                    selectedPath={selectedPath}
                    expanded={expanded}
                    forceExpanded={forceExpanded}
                    commentCounts={commentCounts}
                    onToggleFolder={onToggleFolder}
                    onSelectFile={onSelectFile}
                  />
                </div>
              ) : null}
            </div>
          );
        }
        const selected = selectedPath === node.path;
        const comments = commentCounts[node.path] ?? 0;
        const letter = fileStatusLetter(node.file.status);
        return (
          <button
            key={node.path}
            type="button"
            role="treeitem"
            aria-selected={selected}
            title={`${node.path}${node.file.summary ? ` — ${node.file.summary}` : ""}`}
            onClick={() => onSelectFile(node.path)}
            style={{ paddingLeft: indent }}
            className={`lr-tree-row lr-tree-file focus-ring relative flex w-full items-center gap-2 rounded-md pr-2 text-left transition-colors ${
              selected
                ? "lr-tree-row--active bg-[#232a34] text-txt-hi"
                : "text-txt-mid hover:bg-ink-850 hover:text-txt-hi"
            }`}
          >
            <span className="h-4 w-4 shrink-0" aria-hidden="true" />
            <IconFile size={14} className="shrink-0 text-[#adb6c1]" />
            <span
              className={`min-w-0 flex-1 truncate text-[13.5px] ${
                selected ? "font-semibold text-txt-hi" : ""
              }`}
            >
              {node.name}
            </span>
            {comments > 0 ? (
              <span
                title={`${comments} unresolved comment${comments === 1 ? "" : "s"}`}
                className="flex shrink-0 items-center gap-1 text-xs text-[#cbb6ff]"
              >
                <IconComment size={13} />
                <span className="tabular-nums">{comments}</span>
              </span>
            ) : null}
            {letter ? (
              <span
                title={
                  node.file.status === "added"
                    ? "Added"
                    : node.file.status === "modified"
                      ? "Modified"
                      : node.file.status === "renamed"
                        ? "Renamed"
                        : "Deleted"
                }
                className={`w-3.5 shrink-0 text-center text-xs font-medium ${STATUS_LETTER_CLASS[letter]}`}
              >
                {letter}
              </span>
            ) : null}
          </button>
        );
      })}
    </div>
  );
}

export default function Sidebar({
  mobileOpen,
  onMobileOpenChange,
}: {
  mobileOpen?: boolean;
  onMobileOpenChange?: (open: boolean) => void;
} = {}) {
  const ui = useUi();
  const { sidebarOpen, sidebarWidth, summariesRailOpen } = ui;
  const staleness = useSessionStaleness(useReview().session?.id ?? null);
  const route = useRoute();
  const projectID = useProjectID();
  const viewedFiles = useMemo(
    () => viewedForProject(ui.viewedFiles, projectID ?? ""),
    [ui.viewedFiles, projectID],
  );
  const entry = useStack();
  const review = useReview();
  const isNarrow = useIsNarrow();
  const [localDrawerOpen, setLocalDrawerOpen] = useState(false);
  const drawerOpen = mobileOpen ?? localDrawerOpen;
  const setDrawerOpen = (open: boolean) =>
    (onMobileOpenChange ?? setLocalDrawerOpen)(open);
  const open = isNarrow ? drawerOpen : sidebarOpen;

  const [layerQuery, setLayerQuery] = useState("");
  const [fileQuery, setFileQuery] = useState("");
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const treeScrollRef = useRef<HTMLDivElement | null>(null);

  const layers = useMemo(
    () => (entry.status === "ready" ? entry.stack.layers : []),
    [entry],
  );
  const files = useMemo(() => allChangedFiles(layers), [layers]);
  const progress = useMemo(
    () => layerProgress(layers, viewedFiles),
    [layers, viewedFiles],
  );
  const progressByLayer = useMemo(
    () => new Map(progress.rows.map((row) => [row.layer.id, row])),
    [progress],
  );
  const commentCounts = useMemo(
    () => unresolvedByFile(review.feedback),
    [review.feedback],
  );
  const fileProg = useMemo(
    () => fileProgress(files, viewedFiles),
    [files, viewedFiles],
  );

  const showFilesPane = route.name === "files";
  const layersSelected = route.name === "layer";
  const selectedFile = showFilesPane ? route.file : undefined;
  const selectedFileLayer = selectedFile
    ? layers.find((layer) => layer.files.some((file) => file.path === selectedFile))
    : undefined;
  const currentLayerId =
    layersSelected
      ? route.layerId
      : selectedFileLayer?.id ?? layers[0]?.id ?? 1;
  const pending = unresolvedCount(review.feedback);

  const fullTree = useMemo(() => sidebarFileTree(files, ""), [files]);
  const visibleTree = useMemo(
    () => sidebarFileTree(files, fileQuery),
    [files, fileQuery],
  );
  const filteredLayers = useMemo(
    () => filterLayers(layers, layerQuery),
    [layers, layerQuery],
  );

  const toggle = () => {
    if (isNarrow) {
      setDrawerOpen(!drawerOpen);
    } else {
      setUi({ sidebarOpen: !sidebarOpen });
    }
  };

  // Navigate + dismiss the drawer, even when the target equals the current
  // route (the routeKey effect only fires on real route changes).
  const go = (hash: string) => {
    if (isNarrow) setDrawerOpen(false);
    navigate(hash);
  };

  // Close the overlay after any navigation so it never covers the content
  // the user just asked for.
  const routeKey = route.name === "layer" ? `layer:${route.layerId}` : route.name;
  useEffect(() => {
    if (isNarrow) setDrawerOpen(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [routeKey, isNarrow]);

  useEffect(() => {
    if (!isNarrow) setDrawerOpen(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isNarrow]);

  useEffect(() => {
    if (!isNarrow || !drawerOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setDrawerOpen(false);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isNarrow, drawerOpen]);

  // Reveal the routed file's ancestors whenever the selected file changes.
  useEffect(() => {
    if (!selectedFile) return;
    const ancestors = ancestorFolders(selectedFile);
    if (ancestors.length === 0) return;
    setExpanded((prev) => {
      const missing = ancestors.filter((path) => prev[path] === false);
      if (missing.length === 0) return prev;
      return {
        ...prev,
        ...Object.fromEntries(missing.map((path) => [path, true])),
      };
    });
  }, [selectedFile]);

  const toggleFolder = (path: string) =>
    setExpanded((prev) => ({ ...prev, [path]: prev[path] === false }));

  const startDrag = (e: ReactPointerEvent<HTMLDivElement>) => {
    e.preventDefault();
    const startX = e.clientX;
    const startW = sidebarWidth;
    document.body.style.userSelect = "none";
    const onMove = (ev: PointerEvent) => {
      const w = Math.min(MAX_W, Math.max(MIN_W, startW + (ev.clientX - startX)));
      setUi({ sidebarWidth: w });
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      document.body.style.userSelect = "";
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  };

  if (!open) {
    if (isNarrow) return null;
    return (
      <aside
        aria-label="Review navigation"
        className="flex h-full w-12 shrink-0 flex-col items-center gap-1 border-r border-ink-700 bg-ink-900 py-2"
      >
        <IconBtn label="Expand sidebar" onClick={toggle}>
          <IconPanel />
        </IconBtn>
        <IconBtn label="Search" onClick={() => setUi({ searchOpen: true })}>
          <IconSearch />
        </IconBtn>
        <span className="mt-auto flex flex-col items-center gap-1">
          <PhoneButton />
          <IconBtn label="Settings" onClick={() => openSettings()}>
            <SlidersIcon />
          </IconBtn>
        </span>
      </aside>
    );
  }

  const filterProps = showFilesPane
    ? {
        query: fileQuery,
        setQuery: setFileQuery,
        label: "Filter files",
      }
    : {
        query: layerQuery,
        setQuery: setLayerQuery,
        label: "Filter layers",
      };

  return (
    <>
      {isNarrow ? (
        <div
          onClick={() => setDrawerOpen(false)}
          className="lr-sidebar-backdrop fixed inset-0 z-[55] bg-black/60"
          aria-hidden="true"
        />
      ) : null}
      <aside
        aria-label="Review navigation"
        aria-modal={isNarrow ? true : undefined}
        role={isNarrow ? "dialog" : undefined}
        className={`${
          isNarrow
            ? "lr-sidebar lr-sidebar--drawer fixed inset-y-0 left-0 z-[60] flex h-full flex-col border-r border-ink-700 bg-ink-900 shadow-pop"
            : "lr-sidebar relative flex h-full shrink-0 flex-col border-r border-ink-700 bg-ink-900"
        }`}
        style={{ width: isNarrow ? "min(300px, 88vw)" : sidebarWidth }}
      >
        <div className="flex h-11 shrink-0 items-center gap-2 px-3">
          <a href="/projects" aria-label="All projects" className="focus-ring flex min-w-0 items-center rounded-md">
            <Brand />
          </a>
          {!isNarrow && staleness.stale && staleness.staleness ? (
            <StaleBadge staleness={staleness.staleness} align="start" />
          ) : null}
          {isNarrow ? (
            <button
              type="button"
              onClick={() => setDrawerOpen(false)}
              aria-label="Close navigation"
              className="lr-icon-button focus-ring ml-auto inline-flex items-center justify-center rounded-md text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi"
            >
              <IconX size={18} />
            </button>
          ) : (
            <button
              type="button"
              aria-label={sidebarOpen || summariesRailOpen ? "Collapse both sidebars" : "Expand both sidebars"}
              title={sidebarOpen || summariesRailOpen ? "Collapse both sidebars" : "Expand both sidebars"}
              onClick={() => {
                const next = !(sidebarOpen || summariesRailOpen);
                setUi({ sidebarOpen: next, summariesRailOpen: next });
              }}
              className="focus-ring ml-auto inline-flex size-8 items-center justify-center rounded-md text-txt-mid hover:bg-ink-700 hover:text-txt-hi"
            >
              <IconPanel size={17} />
            </button>
          )}
        </div>

        <div
          role="tablist"
          aria-label="Review views"
          className="flex h-9 shrink-0 items-stretch gap-4 border-b border-ink-700 px-3"
        >
          <GenerationHover narrow>
          <SidebarTab
            active={layersSelected}
            label="Layers"
            mark={<GenerationMark pass="layers" />}
            icon={<IconLayers size={16} />}
            onClick={() =>
              go(
                routeToHash({
                  name: "layer",
                  layerId: currentLayerId,
                  projectID: route.projectID,
                }),
              )
            }
          />
          </GenerationHover>
          <SidebarTab
            active={showFilesPane}
            label="Files"
            icon={<IconFile size={15} />}
            badge={files.length}
            onClick={() =>
              go(routeToHash({ name: "files", projectID: route.projectID }))
            }
          />
        </div>

        <div className="shrink-0 px-3 py-2">
          <div className="lr-sidebar-filter relative">
            <IconSearch
              size={15}
              className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-txt-lo"
            />
            <input
              type="text"
              enterKeyHint="search"
              aria-label={filterProps.label}
              placeholder={filterProps.label}
              value={filterProps.query}
              onChange={(e) => filterProps.setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Escape" && filterProps.query) {
                  e.stopPropagation();
                  filterProps.setQuery("");
                }
              }}
              className="lr-sidebar-input w-full rounded-md border border-ink-500 bg-ink-950 pl-9 pr-10 text-txt-hi outline-none placeholder:text-txt-lo focus:border-acc-blue/70"
            />
            <button
              type="button"
              onClick={() => setUi({ searchOpen: true })}
              aria-label="Open search"
              title="Search all files and layers (⌘K)"
              className="lr-sidebar-filter-action focus-ring absolute right-1 top-1/2 inline-flex -translate-y-1/2 items-center justify-center rounded text-txt-lo transition-colors hover:bg-ink-700 hover:text-txt-hi"
            >
              <FilterIcon />
            </button>
          </div>
        </div>

        {showFilesPane ? (
          <>
            <div className="shrink-0 border-b border-ink-700 px-4 py-2">
              <div className="text-sm text-txt-mid">
                <span className="tabular-nums text-txt-hi">{fileProg.viewed}</span> of{" "}
                <span className="tabular-nums text-txt-hi">{fileProg.total}</span> files
                viewed
              </div>
              <div
                role="progressbar"
                aria-label="Files viewed"
                aria-valuemin={0}
                aria-valuemax={fileProg.total}
                aria-valuenow={fileProg.viewed}
                className="mt-3 h-[5px] overflow-hidden rounded-[2px] bg-[#343941]"
              >
                <div
                  className="h-full rounded-[2px] bg-[#52c78a] transition-[width]"
                  style={{ width: `${fileProg.percent}%` }}
                />
              </div>
            </div>
            <div
              ref={treeScrollRef}
              className="min-h-0 flex-1 overflow-y-auto px-2 py-2"
            >
              {visibleTree.length > 0 ? (
                <TreeBranch
                  nodes={visibleTree}
                  level={0}
                  selectedPath={selectedFile}
                  expanded={expanded}
                  forceExpanded={fileQuery.trim().length > 0}
                  commentCounts={commentCounts}
                  onToggleFolder={toggleFolder}
                  onSelectFile={(path) =>
                    go(routeToHash({ name: "files", file: path, projectID: route.projectID }))
                  }
                />
              ) : (
                <div className="px-2 py-4 text-xs text-txt-faint">
                  {files.length === 0 ? "No files" : "No matching files"}
                </div>
              )}
            </div>
          </>
        ) : (
          <>
            <nav
              aria-label="Primary"
              className="flex shrink-0 flex-col border-b border-ink-700 px-3 py-1"
            >
              <GenerationHover>
              <button
                type="button"
                onClick={() =>
                  go(routeToHash({ name: "overview", projectID: route.projectID }))
                }
                aria-current={route.name === "overview" ? "page" : undefined}
                className={navRowCls(route.name === "overview")}
              >
                <IconHome size={16} className="shrink-0" />
                <span className="mr-auto">Overview</span>
                <GenerationMark />
              </button>
              </GenerationHover>
              <button
                type="button"
                onClick={() =>
                  go(routeToHash({ name: "blast", projectID: route.projectID }))
                }
                aria-current={route.name === "blast" ? "page" : undefined}
                className={navRowCls(route.name === "blast")}
              >
                <IconPulse
                  size={16}
                  className={`shrink-0 ${
                    entry.status === "ready" && entry.stack.securityConcerns.length > 0
                      ? "animate-pulse text-crit motion-reduce:animate-none"
                      : ""
                  }`}
                />
                <span>Security blast radius</span>
              </button>
            </nav>

            <div className="shrink-0 border-b border-ink-700 px-4 pb-4 pt-3">
              <div className="text-sm text-txt-mid">
                <span className="tabular-nums text-txt-hi">{progress.reviewed}</span> of{" "}
                <span className="tabular-nums text-txt-hi">{progress.total}</span> layer
                {progress.total === 1 ? "" : "s"} reviewed
              </div>
              <div
                role="progressbar"
                aria-label="Layers reviewed"
                aria-valuemin={0}
                aria-valuemax={progress.total}
                aria-valuenow={progress.reviewed}
                className="mt-1.5 flex min-h-[5px] gap-1.5"
              >
                {progress.rows.map((row) => (
                  <span
                    key={row.layer.id}
                    aria-hidden="true"
                    className={`h-[5px] flex-1 rounded-[2px] transition-colors ${
                      row.reviewed ? "bg-[#52c78a]" : "bg-[#343941]"
                    }`}
                  />
                ))}
              </div>
            </div>

            <div className="min-h-0 flex-1 overflow-y-auto px-2 py-2">
              <LayerListStatus />
              {entry.status === "loading" ? (
                <div className="px-2 py-4 text-xs text-txt-faint">Loading layers…</div>
              ) : filteredLayers.length === 0 ? (
                <div className="px-2 py-4 text-xs text-txt-faint">
                  {layers.length === 0 ? "No layers yet" : "No matching layers"}
                </div>
              ) : (
                <div className="flex flex-col">
                  {filteredLayers.map((layer, index) => {
                    const row = progressByLayer.get(layer.id);
                    const active = layersSelected && route.layerId === layer.id;
                    const comments = layerCommentCount(layer, commentCounts);
                    const findings =
                      layer.findings ??
                      (layer.critical ?? 0) +
                        (layer.major ?? 0) +
                        (layer.minor ?? 0) +
                        (layer.trivial ?? 0);
                    const reviewed = row?.reviewed ?? false;
                    const markerCls = reviewed
                      ? "border-[#52c78a] bg-[#14271f] text-[#52c78a]"
                      : active
                        ? "border-[#68afff] bg-[#1a2430] text-[#8fc0ff]"
                        : "border-ink-500 bg-ink-900 text-txt-mid";
                    return (
                      <button
                        key={layer.id}
                        type="button"
                        aria-current={active ? "page" : undefined}
                        onClick={() =>
                          go(
                            routeToHash({
                              name: "layer",
                              layerId: layer.id,
                              projectID: route.projectID,
                            }),
                          )
                        }
                        className={`lr-sidebar-row focus-ring relative flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left transition-colors ${
                          active
                            ? "lr-sidebar-row--active bg-[#232a34]"
                            : "hover:bg-ink-850"
                        }`}
                      >
                        {index < filteredLayers.length - 1 ? (
                          <span aria-hidden="true" className="lr-layer-connector" />
                        ) : null}
                        <span
                          className={`relative z-10 flex h-5 w-5 shrink-0 items-center justify-center rounded border text-[11px] font-medium tabular-nums ${markerCls}`}
                        >
                          {reviewed ? (
                            <IconCheck size={13} />
                          ) : (
                            layer.id
                          )}
                        </span>
                        <span className="min-w-0 flex-1">
                          <span className={`block truncate text-[13px] text-txt-hi ${active ? "font-semibold" : "font-medium"}`}>
                            {layer.title}
                          </span>
                          <span className="flex flex-wrap items-center gap-x-2.5 text-[11px] leading-4 text-txt-lo">
                            <span className="flex items-center gap-1 whitespace-nowrap tabular-nums" title={row?.label}>
                              <IconFile size={11} aria-hidden="true" />
                              <span aria-hidden="true">
                                {row?.viewedFiles ? `${row.viewedFiles}/${row.totalFiles}` : (row?.totalFiles ?? 0)}
                              </span>
                              <span className="sr-only">{row?.label}</span>
                            </span>
                            <span className="whitespace-nowrap font-mono tabular-nums" title="Product changes, test lines excluded">
                              <span className="sr-only">Product changes: </span>
                              <span className="text-[#70d6a6]">+{row?.added ?? 0}</span>{" "}
                              <span className="text-[#ff9797]">−{row?.deleted ?? 0}</span>
                            </span>
                            {(row?.testAdded ?? 0) > 0 || (row?.testDeleted ?? 0) > 0 ? (
                              <span className="flex items-center gap-1 whitespace-nowrap rounded border border-ink-600 px-1 font-mono text-[10px] tabular-nums" title="Test changes">
                                <span className="text-[#cbb6ff]"><IconFlask size={10} /></span>
                                <span className="sr-only">Test changes: </span>
                                <span className="text-[#70d6a6]">+{row?.testAdded ?? 0}</span>
                                <span className="text-[#ff9797]">−{row?.testDeleted ?? 0}</span>
                              </span>
                            ) : null}
                            {findings > 0 ? (
                              <span title={findingLabel(findings)} className="flex items-center gap-1 text-[#efbd6b]">
                                <Dot color="#efbd6b" label={findingLabel(findings)} />
                                {findings}
                              </span>
                            ) : null}
                            {comments > 0 ? (
                              <span title={`${comments} unresolved comment${comments === 1 ? "" : "s"}`} className="flex items-center gap-1 text-[#cbb6ff]">
                                <IconComment size={11} />
                                {comments}
                              </span>
                            ) : null}
                          </span>
                        </span>
                      </button>
                    );
                  })}
                </div>
              )}
            </div>
          </>
        )}

        <div className="lr-sidebar-footer flex shrink-0 items-center gap-1 border-t border-ink-700 bg-ink-900 px-2 py-1">
          <IconBtn label="Settings" onClick={() => openSettings()}>
            <SlidersIcon />
          </IconBtn>
          <IconBtn label="Review history" onClick={() => go(routeToHash({ name: "history", projectID: route.projectID }))}>
            <IconClock size={16} />
          </IconBtn>
          <PhoneButton />
          <HeaderActions docked />
        </div>

        {!isNarrow ? (
          <div
            onPointerDown={startDrag}
            role="separator"
            aria-orientation="vertical"
            aria-label="Resize sidebar"
            className="absolute inset-y-0 right-0 z-10 w-1 cursor-col-resize hover:bg-ink-600"
          />
        ) : null}
      </aside>
    </>
  );
}

/** Left rail for pages without the review sidebar, so Settings is always bottom-left. */
export function SettingsRail() {
  return (
    <nav
      aria-label="Application"
      className="flex h-full w-12 shrink-0 flex-col items-center justify-end gap-1 border-r border-ink-700 bg-ink-900 py-2"
    >
      <PhoneButton />
      <IconBtn label="Settings" onClick={() => openSettings()}>
        <SlidersIcon />
      </IconBtn>
    </nav>
  );
}
