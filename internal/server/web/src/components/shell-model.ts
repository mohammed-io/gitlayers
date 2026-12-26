import type { Feedback, Layer, LayerFile, PR } from "../types";
import {
  ancestorFolders,
  buildTree,
  firstFolderPath,
  type TreeNode,
} from "../pages/files/tree.ts";

// ---------- pure sidebar / header models ----------
// Kept free of React so the shell's navigation, progress and filtering rules
// are directly testable.

/** Ordered segment-prefix match used by the sidebar file filter. */
export function matchesPathQuery(path: string, query: string): boolean {
  const tokens = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (tokens.length === 0) return true;
  const segs = path.toLowerCase().split("/");
  let i = 0;
  for (const token of tokens) {
    let j = i;
    while (j < segs.length && !segs[j].startsWith(token)) j++;
    if (j >= segs.length) return false;
    i = j + 1;
  }
  return true;
}

/** Keep only files matching every query token, pruning empty folders. */
export function filterTree(nodes: TreeNode[], query: string): TreeNode[] {
  if (!query.trim()) return nodes;
  const out: TreeNode[] = [];
  for (const node of nodes) {
    if (node.kind === "file") {
      if (matchesPathQuery(node.path, query)) out.push(node);
    } else {
      const children = filterTree(node.children, query);
      if (children.length > 0) out.push({ ...node, children });
    }
  }
  return out;
}

/** Build the nested file tree for the sidebar's Files tab. */
export function sidebarFileTree(files: LayerFile[], query: string): TreeNode[] {
  return filterTree(buildTree(files), query);
}

/** Ordered token match against a layer's title and changed file paths. */
export function filterLayers(layers: Layer[], query: string): Layer[] {
  const tokens = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (tokens.length === 0) return layers;
  const matches = (layer: Layer) => {
    const haystack = [
      layer.title,
      ...layer.files.map((file) => file.path),
    ]
      .join(" ")
      .toLowerCase();
    const words = haystack.split(/[\s/]+/);
    return tokens.every((token) =>
      words.some((word) => word.startsWith(token)),
    );
  };
  return layers.filter(matches);
}

/** Folder paths that should start expanded: the selected file's ancestors, or the first folder. */
export function initialExpandedFolders(
  nodes: TreeNode[],
  selectedPath?: string,
): string[] {
  if (selectedPath) {
    const ancestors = ancestorFolders(selectedPath);
    if (ancestors.length > 0) return ancestors;
  }
  const first = firstFolderPath(nodes);
  return first ? [first] : [];
}

export interface LayerProgressRow {
  layer: Layer;
  totalFiles: number;
  viewedFiles: number;
  reviewed: boolean;
  /** Product line counts: total minus test lines. */
  added: number;
  deleted: number;
  testAdded: number;
  testDeleted: number;
  label: string;
}

export interface LayerLineCounts {
  totalAdded: number;
  totalDeleted: number;
  testAdded: number;
  testDeleted: number;
  productAdded: number;
  productDeleted: number;
}

/**
 * Layer totals split into product and test lines. The backend test counts
 * come from the existing test_file marker; older payloads without them fall
 * back to per-file counts or zero test lines.
 */
export function layerLineCounts(layer: Layer): LayerLineCounts {
  const fileAdded = layer.files.reduce((sum, file) => sum + (file.added ?? 0), 0);
  const fileDeleted = layer.files.reduce((sum, file) => sum + (file.deleted ?? 0), 0);
  const totalAdded =
    layer.files.length > 0 ? fileAdded : (layer.additions ?? 0);
  const totalDeleted =
    layer.files.length > 0 ? fileDeleted : (layer.deletions ?? 0);
  const fileTestAdded = layer.files.reduce(
    (sum, file) => sum + (file.testAdded ?? 0),
    0,
  );
  const fileTestDeleted = layer.files.reduce(
    (sum, file) => sum + (file.testDeleted ?? 0),
    0,
  );
  const clamp = (value: number, max: number) =>
    Math.max(0, Math.min(max, value));
  const testAdded = clamp(
    typeof layer.testAdditions === "number"
      ? layer.testAdditions
      : fileTestAdded,
    totalAdded,
  );
  const testDeleted = clamp(
    typeof layer.testDeletions === "number"
      ? layer.testDeletions
      : fileTestDeleted,
    totalDeleted,
  );
  return {
    totalAdded,
    totalDeleted,
    testAdded,
    testDeleted,
    productAdded: totalAdded - testAdded,
    productDeleted: totalDeleted - testDeleted,
  };
}

export interface LayerProgress {
  total: number;
  reviewed: number;
  rows: LayerProgressRow[];
}

export function layerProgressLabel(totalFiles: number, viewedFiles: number): string {
  const plural = (n: number) => `${n} file${n === 1 ? "" : "s"}`;
  if (totalFiles === 0) return "0 files";
  if (viewedFiles === 0) return plural(totalFiles);
  if (viewedFiles >= totalFiles) return `${plural(viewedFiles)} viewed`;
  return `${viewedFiles} of ${plural(totalFiles)} viewed`;
}

/** Per-layer reviewed state, signed line counts and progress copy. */
export function layerProgress(
  layers: Layer[],
  viewedFiles: Record<string, boolean>,
): LayerProgress {
  const rows = layers.map((layer): LayerProgressRow => {
    const totalFiles = layer.files.length;
    const viewed = layer.files.filter((f) => viewedFiles[f.path]).length;
    const counts = layerLineCounts(layer);
    return {
      layer,
      totalFiles,
      viewedFiles: viewed,
      reviewed: totalFiles > 0 && viewed === totalFiles,
      added: counts.productAdded,
      deleted: counts.productDeleted,
      testAdded: counts.testAdded,
      testDeleted: counts.testDeleted,
      label: layerProgressLabel(totalFiles, viewed),
    };
  });
  return {
    total: layers.length,
    reviewed: rows.filter((row) => row.reviewed).length,
    rows,
  };
}

/** Unresolved feedback counts keyed by file path. */
export function unresolvedByFile(feedback: Feedback[]): Record<string, number> {
  const counts: Record<string, number> = {};
  for (const item of feedback) {
    if (item.resolved) continue;
    counts[item.filePath] = (counts[item.filePath] ?? 0) + 1;
  }
  return counts;
}

/** Unresolved comment count for one layer's files. */
export function layerCommentCount(
  layer: Layer,
  countsByFile: Record<string, number>,
): number {
  return layer.files.reduce(
    (sum, file) => sum + (countsByFile[file.path] ?? 0),
    0,
  );
}

export interface FileProgress {
  total: number;
  viewed: number;
  percent: number;
}

export function fileProgress(
  files: LayerFile[],
  viewedFiles: Record<string, boolean>,
): FileProgress {
  const total = files.length;
  const viewed = files.filter((f) => viewedFiles[f.path]).length;
  return {
    total,
    viewed,
    percent: total === 0 ? 0 : Math.round((viewed / total) * 100),
  };
}

export type FileStatusLetter = "A" | "M" | "R" | "D" | null;

export function fileStatusLetter(status: LayerFile["status"]): FileStatusLetter {
  switch (status) {
    case "added":
      return "A";
    case "modified":
      return "M";
    case "renamed":
      return "R";
    case "deleted":
      return "D";
    default:
      return null;
  }
}

export function findingLabel(count: number): string {
  return `${count} finding${count === 1 ? "" : "s"}`;
}

export interface HeaderContext {
  repo: string;
  primary: string;
  suffix: string;
  title: string;
}

/** Header breadcrumb copy derived from the live stack identity. */
export function headerContext(pr?: PR | null): HeaderContext {
  if (!pr) {
    return {
      repo: "",
      primary: "Loading review…",
      suffix: "",
      title: "Loading review",
    };
  }
  const branchReview = pr.title !== "Working tree review";
  return {
    repo: pr.repo,
    primary: branchReview ? pr.stackTitle : pr.branch,
    suffix: branchReview ? "" : "Working tree",
    title: `${pr.title} · ${pr.repo} · ${pr.branch} · ${pr.totalFiles} files · ${pr.stackTitle}`,
  };
}
