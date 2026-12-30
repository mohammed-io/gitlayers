import type { LayerFile } from "../types.ts";

/** True when every changed line of the file is a test line. */
export function isAllTest(file: Pick<LayerFile, "added" | "deleted" | "testAdded" | "testDeleted">): boolean {
  return file.added + file.deleted > 0 && (file.testAdded ?? 0) === file.added && (file.testDeleted ?? 0) === file.deleted;
}

/**
 * The "tests" and "code" halves of a file list, each with the fold action it
 * offers next: collapse while any of it is open, expand once all are shut.
 */
export function foldGroups<F extends Parameters<typeof isAllTest>[0] & { path: string }>(files: F[], isCollapsed: (path: string) => boolean) {
  return (["tests", "code"] as const)
    .map((name) => {
      const paths = files.filter((f) => isAllTest(f) === (name === "tests")).map((f) => f.path);
      return { name, paths, collapse: !paths.every(isCollapsed) };
    })
    .filter((group) => group.paths.length > 0);
}
