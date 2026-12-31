import { useSyncExternalStore } from "react";

// Tiny external store for cross-component UI state — no context, no effects.
export interface UiState {
  sidebarOpen: boolean;
  sidebarWidth: number;
  searchOpen: boolean;
  /** Searchable shortcut sheet, opened by holding Cmd/Ctrl or from the menu. */
  shortcutsOpen: boolean;
  /** The "Review on your phone" dialog. */
  phoneOpen: boolean;
  detailRailOpen: boolean; // right "review details" rail on overview
  summariesRailOpen: boolean; // right summaries/comments rail on layer + files views
  layerView: "files" | "diagrams";
  /** Canvas diff layout: unified rows or side-by-side columns (QALAMIO-51). */
  diffView: "unified" | "split";
  /** Keyed by fileStateKey(project, path): viewed flags never cross projects. */
  viewedFiles: Record<string, boolean>;
  /** Collapsed file cards, so the keyboard (h/l) can collapse/expand them. Keyed like viewedFiles. */
  collapsedFiles: Record<string, boolean>;
}

/**
 * Project-scoped key for per-file UI state. The same path in two projects is
 * two different files, so viewed/collapsed flags must not be shared.
 */
export function fileStateKey(projectID: string, path: string): string {
  return `${projectID}\u0000${path}`;
}

/** The viewed flags of one project, keyed by plain file path. */
export function viewedForProject(
  viewedFiles: Record<string, boolean>,
  projectID: string,
): Record<string, boolean> {
  const prefix = fileStateKey(projectID, "");
  const out: Record<string, boolean> = {};
  for (const [key, value] of Object.entries(viewedFiles)) {
    if (value && key.startsWith(prefix)) out[key.slice(prefix.length)] = true;
  }
  return out;
}

/** diffView survives reloads (QALAMIO-51 acceptance) via sessionStorage. */
const DIFF_VIEW_KEY = "lr.diffView";

function initialDiffView(): "unified" | "split" {
  try {
    return sessionStorage.getItem(DIFF_VIEW_KEY) === "split" ? "split" : "unified";
  } catch {
    return "unified";
  }
}

let state: UiState = {
  sidebarOpen: true,
  sidebarWidth: 260,
  searchOpen: false,
  shortcutsOpen: false,
  phoneOpen: false,
  detailRailOpen: false,
  summariesRailOpen: true,
  layerView: "files",
  diffView: initialDiffView(),
  viewedFiles: {},
  collapsedFiles: {},
};

const listeners = new Set<() => void>();

function emit() {
  for (const l of listeners) l();
}

export function setUi(patch: Partial<UiState>) {
  state = { ...state, ...patch };
  if (patch.diffView) {
    try {
      sessionStorage.setItem(DIFF_VIEW_KEY, patch.diffView);
    } catch {
      // storage unavailable (private mode): in-memory only
    }
  }
  emit();
}

export function toggleViewed(projectID: string, path: string) {
  const key = fileStateKey(projectID, path);
  state = {
    ...state,
    viewedFiles: { ...state.viewedFiles, [key]: !state.viewedFiles[key] },
  };
  emit();
}

export function setFileCollapsed(
  projectID: string,
  path: string,
  collapsed: boolean,
) {
  const key = fileStateKey(projectID, path);
  if (!!state.collapsedFiles[key] === collapsed) return;
  state = {
    ...state,
    collapsedFiles: { ...state.collapsedFiles, [key]: collapsed },
  };
  emit();
}

/** Current snapshot outside React (tests, non-hook callers). */
export function getUi(): UiState {
  return state;
}

export function useUi(): UiState {
  return useSyncExternalStore(
    (cb) => {
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
    () => state,
    () => state,
  );
}
