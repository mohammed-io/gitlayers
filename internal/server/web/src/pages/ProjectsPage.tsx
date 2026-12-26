import { splitSettings } from "../lib/settings-route";
import { useState, useSyncExternalStore } from "react";
import { useQueries } from "@tanstack/react-query";
import { navigate } from "../router";
import { projectsHash, type PipelineSnapshot, type Stack } from "../types";
import { closeProject, useProjects, type ProjectInfo } from "../lib/projects";
import { keys } from "../lib/query";
import { IconX } from "../ui/icons";
import GithubBrowser from "./projects/GithubBrowser";
import ProjectRow, { type Progress } from "./ProjectRow";
import { githubViewFromHash } from "./projects/github-browser-url";

function subscribeHash(onChange: () => void) {
  window.addEventListener("hashchange", onChange);
  return () => window.removeEventListener("hashchange", onChange);
}

async function getJSON<T>(path: string): Promise<T | undefined> {
  const res = await fetch(path);
  return res.ok ? ((await res.json()) as T) : undefined;
}

/** Open comments on the newest review of a project. */
async function unresolvedComments(id: string): Promise<number> {
  const sessions = await getJSON<{ id: string; createdAt: string }[]>(`/api/projects/${id}/sessions`);
  const latest = [...(sessions ?? [])].sort((a, b) => b.createdAt.localeCompare(a.createdAt))[0];
  if (!latest) return 0;
  const session = await getJSON<{ feedback?: { resolved?: boolean }[] }>(`/api/projects/${id}/sessions/${latest.id}`);
  return session?.feedback?.filter((f) => !f.resolved).length ?? 0;
}

function useProgress(projects: ProjectInfo[]): Record<string, Progress> {
  const results = useQueries({
    queries: projects.map(({ id }) => ({
      queryKey: keys.progress(id),
      refetchInterval: 10_000,
      queryFn: async (): Promise<Progress> => {
        const [pipeline, stack, unresolved] = await Promise.all([
          getJSON<PipelineSnapshot>(`/api/projects/${id}/change-stack/pipeline`),
          getJSON<Stack>(`/api/projects/${id}/change-stack/overview`),
          unresolvedComments(id),
        ]);
        return { pipeline, stack, unresolved };
      },
    })),
  });
  return Object.fromEntries(results.flatMap((result, i) => (result.data ? [[projects[i].id, result.data]] : [])));
}

function CloseButton({ project }: { project: ProjectInfo }) {
  const [armed, setArmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  return (
    <div className="flex flex-wrap items-center gap-2">
      {armed ? (
        <>
          <span className="text-xs text-txt-mid">Close this project?</span>
          <button
            type="button"
            disabled={busy}
            className="focus-ring min-h-9 text-xs font-semibold text-crit hover:underline disabled:opacity-60"
            onClick={() => {
              setBusy(true);
              setError(null);
              closeProject(project.id)
                .then(() => navigate(projectsHash()))
                .catch((e: Error) => {
                  setError(e.message);
                  setBusy(false);
                });
            }}
          >
            {busy ? "Closing…" : "Close project"}
          </button>
          <button
            type="button"
            disabled={busy}
            className="focus-ring min-h-9 text-xs text-txt-lo hover:text-txt-hi disabled:opacity-60"
            onClick={() => setArmed(false)}
          >
            Cancel
          </button>
        </>
      ) : (
        <button
          type="button"
          className="focus-ring inline-flex min-h-9 items-center gap-1 text-xs text-txt-lo hover:text-txt-hi"
          onClick={() => setArmed(true)}
          aria-label={`Close ${project.repo}`}
        >
          <IconX size={12} /> Close
        </button>
      )}
      {error ? (
        <span role="alert" className="text-xs text-crit">
          {error}
        </span>
      ) : null}
    </div>
  );
}

export default function ProjectsPage() {
  const { projects, loaded } = useProjects();
  const progress = useProgress(projects);
  const hash = useSyncExternalStore(subscribeHash, () => splitSettings(window.location.hash).base);
  // Inside a repository or PR the address bar already says where we are.
  if (githubViewFromHash(hash)) {
    return (
      <div className="h-full overflow-y-auto bg-ink-950">
        <GithubBrowser />
      </div>
    );
  }
  return (
    <div className="h-full overflow-y-auto bg-ink-950">
      <div className="mx-auto w-full max-w-[1120px] px-4 py-3 sm:px-6">
        <h1 className="sr-only">Projects</h1>
        <GithubBrowser />

        <div className="mt-4 flex flex-wrap items-baseline justify-between gap-2 pb-1.5">
          <h2 className="text-sm font-semibold text-txt-hi">Open reviews</h2>
          <span className="text-xs text-txt-lo">
            Run <code className="font-mono text-txt-mid">letsreview &lt;repo&gt;</code> to add one
          </span>
        </div>
        <div className="divide-y divide-ink-700 overflow-hidden rounded-lg border border-ink-700 bg-ink-900">
          {!loaded ? (
            <p role="status" className="px-3 py-3 text-sm text-txt-lo">Loading reviews…</p>
          ) : projects.length === 0 ? (
            <p className="px-3 py-3 text-sm text-txt-lo">No open reviews yet.</p>
          ) : (
            [...projects].sort((x, y) => y.createdAt.localeCompare(x.createdAt)).map((project) => (
              <ProjectRow key={project.id} project={project} progress={progress[project.id]} close={<CloseButton project={project} />} />
            ))
          )}
        </div>
      </div>
    </div>
  );
}
