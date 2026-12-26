import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { relativeTime } from "../../pages/projects/github-browser-model";
import { Row, Section } from "./ui";

type Worktree = { id: string; repo: string; number: number; path: string; sizeBytes: number; createdAt: string; lastUsedAt: string };

const size = (bytes: number) => (bytes >= 1e9 ? `${(bytes / 1e9).toFixed(1)} GB` : `${Math.max(1, Math.round(bytes / 1e6))} MB`);

/** Local checkouts letsreview made for large pull requests, with a way out. */
export function StorageTab() {
  const client = useQueryClient();
  const query = useQuery({
    queryKey: ["worktrees"],
    queryFn: async (): Promise<Worktree[]> => {
      const res = await fetch("/api/pulls/worktrees");
      if (!res.ok) throw new Error(`Could not list checkouts (${res.status})`);
      return (await res.json()) as Worktree[];
    },
    refetchInterval: 30_000,
  });
  const remove = useMutation({
    mutationFn: async (id: string) => {
      const res = await fetch(`/api/pulls/worktrees/${encodeURIComponent(id)}`, { method: "DELETE" });
      if (!res.ok) throw new Error((await res.text()).trim() || `Could not remove (${res.status})`);
    },
    onSettled: () => client.invalidateQueries({ queryKey: ["worktrees"] }),
  });

  return (
    <Section title="Local checkouts" note="Made for pull requests too large for GitHub to send as one diff. Removed with their project, or after 14 unused days.">
      {query.isError || remove.isError ? (
        <p role="alert" className="px-4 py-3 text-xs text-crit">{(query.error ?? remove.error)?.message}</p>
      ) : null}
      {query.isPending ? <Row title="Loading…" /> : null}
      {query.data && !query.data.length ? <Row title="No local checkouts" /> : null}
      {query.data?.map((tree) => (
        <Row
          key={tree.id}
          title={`${tree.repo} #${tree.number}`}
          description={
            <>
              {size(tree.sizeBytes)} · used {relativeTime(tree.lastUsedAt)}
              <span className="block break-all font-mono">{tree.path}</span>
            </>
          }
        >
          <button type="button" disabled={remove.isPending} onClick={() => remove.mutate(tree.id)} className="focus-ring min-h-9 rounded-md border border-ink-600 px-3 text-xs font-semibold text-txt-hi hover:bg-ink-800 disabled:opacity-50">
            Remove
          </button>
        </Row>
      ))}
    </Section>
  );
}
