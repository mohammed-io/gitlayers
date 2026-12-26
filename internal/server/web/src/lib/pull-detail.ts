import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

export type User = { login: string; avatarUrl: string };
export type Reviewer = User & { state: "requested" | "approved" | "changes_requested" | "commented" };
export type Label = { name: string; color: string };
export type Check = { name: string; state: "success" | "failure" | "pending" | "neutral"; detail: string; url: string };

export type PullDetail = {
  title: string;
  headSha: string;
  baseRef: string;
  headRef: string;
  state: "open" | "closed" | "merged";
  isDraft: boolean;
  locked: boolean;
  mergeable: "mergeable" | "conflicting" | "unknown";
  author: User;
  reviewers: Reviewer[];
  assignees: User[];
  labels: Label[];
  milestone: { number: number; title: string } | null;
  projects: { title: string; url: string }[];
  linkedIssues: { number: number; title: string; url: string }[];
  deployments: { environment: string; state: string; url: string }[];
  participants: User[];
  checks: Check[];
  commits: number;
  forcePushes: number;
  comments: number;
  approvals: number;
  viewerLogin: string;
  canWrite: boolean;
  mergeMethods: ("squash" | "merge" | "rebase")[];
  mergeState?: "clean" | "unstable" | "blocked" | "behind" | "dirty" | "draft" | "unknown";
  reviewDecision?: "approved" | "changes_requested" | "review_required" | "";
  requiredApprovals?: number;
  mergedBy?: User | null;
  mergedAt?: string;
  mergeCommitSha?: string;
  mergeCommitUrl?: string;
  headBranchExists?: boolean;
  revertUrl?: string;
};

export type PullOptions = { users: User[]; labels: Label[]; milestones: { number: number; title: string }[] };

export type PullAction =
  | { action: "set-reviewers" | "set-assignees" | "request-review-and-assign"; logins: string[] }
  | { action: "set-labels"; labels: string[] }
  | { action: "set-milestone"; number: number }
  | { action: "set-title"; title: string }
  | { action: "comment"; body: string }
  | { action: "restore-branch" | "delete-branch" | "revert" }
  | { action: "convert-to-draft" | "ready-for-review" | "close" | "reopen" | "lock" | "unlock" }
  | { action: "merge"; method: string; expectedHeadSha: string };

async function post<T>(path: string, body: unknown): Promise<T> {
  const res = await fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok) throw new Error((await res.text()).trim() || `GitHub request failed (${res.status})`);
  return (await res.json()) as T;
}

const detailKey = (url: string) => ["pull-detail", url] as const;

export function usePullDetail(url: string) {
  return useQuery({
    queryKey: detailKey(url),
    enabled: url !== "",
    queryFn: () => post<PullDetail>("/api/pulls/detail", { url }),
    staleTime: 30_000,
    // Checks and reviews move on their own while the page is open.
    refetchInterval: 60_000,
  });
}

export function usePullOptions(url: string, enabled: boolean) {
  return useQuery({
    queryKey: ["pull-options", url],
    queryFn: () => post<PullOptions>("/api/pulls/options", { url }),
    enabled,
    staleTime: 5 * 60_000,
  });
}

/** Every write goes through here; GitHub's answer replaces the cached detail. */
export function usePullAction(url: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (action: PullAction) => post<PullDetail>("/api/pulls/action", { url, ...action }),
    onSuccess: (detail, sent) => {
      client.setQueryData(detailKey(url), detail);
      if (sent.action === "comment") void client.invalidateQueries({ queryKey: ["pull-conversation"] });
    },
  });
}
