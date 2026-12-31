import { useQuery } from "@tanstack/react-query";
import { getProjectID } from "./api";
import { pollEvery } from "./remote.ts";
import {
  requestAskQuestion,
  requestHunks,
  type AskQuestionResponse,
  type HunkItem,
  type HunkQuestion,
  type HunksResponse,
  type ReviewProgress,
} from "./feedback-evidence";
import { queryClient, useProjectID } from "./query";

// ---------- hunk questions/answers (REVIEW-API.md) ----------
//
// The hunk review surface and the question thread share one query key so
// asking a question invalidates exactly the session's hunks poll, and the
// answer arrives on the same 2s cadence as the rest of the live review.
export const hunkQueryKey = (projectID: string, sessionID: string) =>
  ["hunks", projectID, sessionID] as const;

export interface HunksState {
  status: "loading" | "ready" | "error";
  data?: HunksResponse;
  hunks: HunkItem[];
  progress?: ReviewProgress;
}

/** Share the catalog across the whole layer. Poll only while awaiting an answer. */
export function useHunks(sessionID: string | null): HunksState {
  const projectID = useProjectID();
  const query = useQuery({
    queryKey:
      projectID && sessionID
        ? hunkQueryKey(projectID, sessionID)
        : (["hunks", "none"] as const),
    enabled: !!projectID && !!sessionID,
    queryFn: () => requestHunks(projectID!, sessionID!),
    staleTime: Infinity,
    refetchInterval: q => q.state.data?.progress?.openQuestions ? pollEvery(2000) : false,
  });
  if (!sessionID || query.isPending) return { status: "loading", hunks: [] };
  if (query.isError) return { status: "error", hunks: [] };
  return {
    status: "ready",
    data: query.data,
    hunks: query.data?.hunks ?? [],
    progress: query.data?.progress,
  };
}

/** One hunk's questions, refreshed by the shared hunks poll. */
export function useHunkQuestions(
  sessionID: string | null,
  hunkID: string | null,
): { status: HunksState["status"]; questions: HunkQuestion[] } {
  const state = useHunks(sessionID);
  if (!hunkID) return { status: state.status, questions: [] };
  const hunk = state.hunks.find((h) => h.id === hunkID);
  return { status: state.status, questions: hunk?.questions ?? [] };
}

/**
 * Ask a hunk question through the human-only endpoint. Returns null on
 * failure so callers can keep the draft and show a retry hint.
 */
export async function askHunkQuestion(
  sessionID: string | null,
  hunkID: string,
  question: string,
): Promise<AskQuestionResponse | null> {
  const trimmed = question.trim();
  if (!sessionID || !hunkID || !trimmed) return null;
  const projectID = await getProjectID();
  if (!projectID) return null;
  try {
    const result = await requestAskQuestion(projectID, sessionID, hunkID, trimmed);
    await queryClient.invalidateQueries({
      queryKey: hunkQueryKey(projectID, sessionID),
    });
    return result;
  } catch {
    return null;
  }
}
