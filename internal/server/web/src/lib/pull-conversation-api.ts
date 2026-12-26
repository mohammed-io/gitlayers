// Read-only client for PR conversations. Called only when a reader opens the
// conversation section. The server reads GitHub on each call; nothing is
// cached on disk and nothing here writes to GitHub.

import { PullApiError, type PullApiErrorPayload } from "../pages/projects/github-browser-api";
import type { PullConversation } from "./pull-conversation";

export type ConversationSource =
  | { kind: "url"; url: string }
  | { kind: "project"; projectID: string };

async function readError(res: Response): Promise<PullApiError> {
  let payload: PullApiErrorPayload = {};
  try {
    payload = (await res.json()) as PullApiErrorPayload;
  } catch {
    // Non-JSON error body; the status is enough.
  }
  return new PullApiError(res.status, payload);
}

export async function fetchPullConversation(
  source: ConversationSource,
  signal?: AbortSignal,
): Promise<PullConversation> {
  const res =
    source.kind === "url"
      ? await fetch("/api/pulls/conversation", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ url: source.url }),
          signal,
        })
      : await fetch(
          `/api/pulls/project/${encodeURIComponent(source.projectID)}/conversation`,
          { signal },
        );
  if (!res.ok) throw await readError(res);
  return (await res.json()) as PullConversation;
}

export function conversationQueryKey(source: ConversationSource): readonly string[] {
  return source.kind === "url"
    ? ["pull-conversation", "url", source.url]
    : ["pull-conversation", "project", source.projectID];
}
