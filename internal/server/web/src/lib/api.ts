import { appLocation } from "./location";
import { useQuery } from "@tanstack/react-query";
import type { Stack } from "../types";
import { projectsHash } from "../types";
import { navigate } from "../router";
import { keys, queryClient, useProjectID } from "./query";
import { pollEvery } from "./remote.ts";

/**
 * Change-stack data via TanStack Query. The overview is cached by project;
 * a lightweight revision query polls every 2s and invalidates the stack
 * (plus per-layer/file caches) only when the revision actually changes —
 * so a full-page refresh loads once instead of flashing through a forced
 * reload.
 */

export type StackEntry =
  | { status: "loading" }
  | { status: "ready"; stack: Stack }
  | { status: "error" };

// ---------- project resolution ----------

/** Project ID embedded in the current hash route, if any. */
export function projectIDFromHash(): string | null {
  const m = appLocation().match(/^#\/project\/([^/?]+)/);
  return m ? m[1] : null;
}

/**
 * The project this browser reviews: the hash route's project ID, or null.
 * There is no default project — a null answer means "no project selected"
 * (the projects list) or static demo preview. Hash-only by design: query
 * params and server defaults were how the wrong-project bug happened.
 */
export function getProjectID(): Promise<string | null> {
  return Promise.resolve(projectIDFromHash());
}

// ---------- fetching ----------

async function fetchStack(projectID: string): Promise<Stack> {
  const res = await fetch(`/api/projects/${projectID}/change-stack/overview`);
  if (res.status === 404) {
    // The project was closed or expired under us — back to the list.
    navigate(projectsHash());
  }
  if (!res.ok) throw new Error(`overview: ${res.status}`);
  return (await res.json()) as Stack;
}

async function fetchRevision(projectID: string): Promise<string | null> {
  const res = await fetch(`/api/projects/${projectID}/change-stack/revision`);
  if (!res.ok) throw new Error(`revision: ${res.status}`);
  const json = (await res.json()) as { revision?: string };
  return json.revision ?? null;
}

/**
 * Revision poll (2s, same cadence as the old live-diff UI). Compares against
 * the previously seen revision and invalidates the stack + per-layer/file
 * caches only on a real change — never on first load, so mounting never
 * flashes through a forced reload.
 */
function useRevisionSync(projectID: string | null, watching: boolean) {
  useQuery({
    queryKey: projectID ? keys.revision(projectID) : ["revision", "none"],
    enabled: !!projectID && watching,
    refetchInterval: pollEvery(2000),
    // Revisions are cheap markers, not display data — keep polling even
    // when the tab regains focus mid-review.
    refetchOnWindowFocus: true,
    queryFn: async () => {
      const revision = await fetchRevision(projectID!);
      const prev = queryClient.getQueryData<string | null>(
        keys.revision(projectID!),
      );
      if (prev != null && revision != null && prev !== revision) {
        // The working tree (or pipeline outputs) moved: drop everything
        // derived from the old revision; active queries refetch once.
        void queryClient.invalidateQueries({
          queryKey: keys.stack(projectID!),
        });
        void queryClient.invalidateQueries({
          queryKey: ["layer", projectID!],
        });
        void queryClient.invalidateQueries({
          queryKey: ["hunks", projectID!],
        });
        void queryClient.invalidateQueries({
          queryKey: keys.files(projectID!),
        });
        void queryClient.invalidateQueries({
          queryKey: ["file", projectID!],
        });
      }
      return revision;
    },
  });
}

// ---------- hooks ----------

export function useStack(): StackEntry {
  const projectID = useProjectID();
  const query = useQuery({
    queryKey: keys.stack(projectID ?? ""),
    // App sends project-less URLs to the projects list.
    enabled: !!projectID,
    // The overview is big; the revision poll owns freshness. Keep it
    // cached while mounted so tab switches don't refetch the world.
    staleTime: Infinity,
    queryFn: () => fetchStack(projectID!),
  });
  useRevisionSync(projectID, !!query.data && !query.isError);
  if (query.isError) return { status: "error" };
  if (!query.data) return { status: "loading" };
  return { status: "ready", stack: query.data };
}

/** Force a stack reload (e.g. after submitting a review). */
export function refreshStack() {
  const projectID = projectIDFromHash();
  if (projectID) {
    void queryClient.invalidateQueries({
      queryKey: keys.stack(projectID),
    });
  }
}
