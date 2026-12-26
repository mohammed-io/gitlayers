import { useMemo } from "react";
import type { LayerFile } from "../../types";
import { useHunks } from "../../lib/hunk-questions";
import { useReview } from "../../lib/feedback";
import {
  entriesForLayer,
  entriesFromSummaries,
  type HunkEntry,
  type ReviewHunkItem,
} from "./review-hunks-model";

/**
 * Session hunks shared with the rest of the review canvas (REVIEW-API.md)
 * through the shared session query. The endpoint is newer than the rest
 * of the stack; an unavailable/erroring endpoint is not an error state for
 * the page — callers fall back to the layer's describe hunk summaries so
 * offline demo and older artifacts keep rendering.
 */
export function useSessionHunks(): ReviewHunkItem[] {
  const review = useReview();
  return useHunks(review.session?.id ?? null).hunks;
}

/**
 * The layer's review hunk entries: live session hunks when the server has
 * them for this layer's files, otherwise the describe pass's per-hunk
 * summaries (even offline demo).
 */
export function useLayerHunkEntries(
  layerId: number | undefined,
  files: LayerFile[],
): HunkEntry[] {
  const hunks = useSessionHunks();
  const sessionEntries = useMemo(
    () => entriesForLayer(hunks, layerId, files),
    [hunks, layerId, files],
  );
  return useMemo(() => sessionEntries.length ? sessionEntries : entriesFromSummaries(files), [sessionEntries, files]);
}
