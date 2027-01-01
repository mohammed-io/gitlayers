import { projectPath } from "../types";
import type { ReactNode } from "react";
import { formatDuration, passElapsed } from "../lib/pipeline";
import type { ProjectInfo } from "../lib/projects";
import type { PipelineSnapshot, Stack } from "../types";

export type Progress = { pipeline?: PipelineSnapshot; stack?: Stack; unresolved?: number };

function relative(iso: string): string {
  const minutes = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 60_000));
  if (minutes < 1) return "just now";
  if (minutes < 90) return `${minutes}m ago`;
  const hours = Math.round(minutes / 60);
  return hours < 36 ? `${hours}h ago` : `${Math.round(hours / 24)}d ago`;
}

const isPullCheckout = (project: ProjectInfo) => /\/(gitlayers|letsreview)\/(pulls|large-pulls)\//.test(project.repoPath.replace(/\\/g, "/"));

/** The one line that says whether this review is ready to read. */
function generation(pipeline?: PipelineSnapshot): { text: string; tone: string } {
  if (!pipeline) return { text: "Loading", tone: "bg-ink-500" };
  const elapsed = formatDuration(pipeline.passes.reduce((total, p) => total + passElapsed(p), 0));
  if (pipeline.stale && pipeline.overall !== "idle") return { text: "Code changed since review", tone: "bg-[#efbd6b]" };
  if (pipeline.overall === "failed") {
    const failed = pipeline.passes.find((p) => p.status === "failed");
    return { text: `${failed?.title ?? "Generation"} failed`, tone: "bg-crit" };
  }
  if (pipeline.overall === "running" || pipeline.overall === "pending") {
    const running = pipeline.passes.find((p) => p.status === "running");
    return { text: `${running?.title ?? "Generating"}… ${elapsed}`, tone: "bg-acc-blue animate-pulse motion-reduce:animate-none" };
  }
  return pipeline.overall === "done"
    ? { text: `Reviewed in ${elapsed}`, tone: "bg-acc-green" }
    : { text: "Not generated", tone: "bg-ink-500" };
}

export default function ProjectRow({ project, progress, close }: { project: ProjectInfo; progress?: Progress; close: ReactNode }) {
  const state = generation(progress?.pipeline);
  const stats = progress?.stack?.overviewStats;
  const pr = isPullCheckout(project);
  const live = !pr && Date.now() - new Date(project.lastPing).getTime() < 30_000;
  const severity = stats?.severity;
  return (
    <article className="flex flex-col gap-1 px-3 py-2.5 hover:bg-ink-850 sm:flex-row sm:items-center sm:gap-4">
      <a href={`${projectPath(project.id)}/overview`} title={project.repoPath} className="focus-ring min-w-0 flex-1 rounded">
        <span className="flex items-center gap-2">
          <span className="truncate text-sm font-semibold text-txt-hi">{project.repo}</span>
          <span className="shrink-0 text-[11px] text-txt-lo">
            {pr ? "PR" : project.pinned ? "MCP" : live ? "Live" : "Idle"}
            {progress?.stack?.pr.branch && !pr ? ` · ${progress.stack.pr.branch}` : ""}
          </span>
        </span>
        <span className="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-txt-lo">
          <span className="flex items-center gap-1.5">
            <span aria-hidden="true" className={`size-1.5 shrink-0 rounded-full ${state.tone}`} />
            {state.text}
          </span>
          {stats ? (
            <>
              <span className="tabular-nums">{stats.files.count} files</span>
              <span className="font-mono tabular-nums">
                <span className="text-acc-green">{stats.files.added}</span> <span className="text-crit">{stats.files.removed}</span>
              </span>
              {stats.layers.count > 1 ? <span className="tabular-nums">{stats.layers.count} layers</span> : null}
              {severity?.critical ? <span className="font-semibold text-crit">{severity.critical} critical</span> : null}
              {severity?.major ? <span className="text-major">{severity.major} major</span> : null}
              {severity?.minor ? <span>{severity.minor} minor</span> : null}
            </>
          ) : null}
          {progress?.unresolved ? <span className="text-[#cbb6ff]">{progress.unresolved} unresolved comments</span> : null}
          <span>{relative(pr ? project.createdAt : project.lastPing)}</span>
        </span>
      </a>
      {close}
    </article>
  );
}
