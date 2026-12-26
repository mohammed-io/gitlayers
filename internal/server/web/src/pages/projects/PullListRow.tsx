import type { PullSummary } from "./github-browser-api";
import { relativeTime } from "./github-browser-model";
import { BranchFlow, PullStateBadge } from "./PullBits";
import { Avatar } from "./PullControls";
import PullRowStats from "./PullRowStats";
import { IconArrowUpRight, IconLayers } from "../../ui/icons";

function shortUpdated(iso?: string): string {
  return iso ? relativeTime(iso) : "";
}

export default function PullListRow({
  pr,
  inferred,
  onSelect,
}: {
  pr: PullSummary;
  inferred: boolean;
  onSelect: () => void;
}) {
  const stack = pr.stack;
  const inGithubStack = stack?.status === "github_stack";
  const stackNumber = stack?.stackNumber ?? stack?.stackId;
  const updated = shortUpdated(pr.updatedAt || pr.createdAt);
  return (
    <article className="group relative transition-colors hover:bg-ink-850">
      <button
        type="button"
        onClick={onSelect}
        aria-label={`Preview pull request #${pr.number}: ${pr.title}`}
        className="focus-ring absolute inset-0 w-full"
      />
      <div className="pointer-events-none relative flex items-start gap-3 px-4 pt-3 sm:px-5">
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
            <span className="min-w-0 break-words text-sm font-semibold leading-5 text-txt-hi group-hover:text-primary">
              {pr.title || `Pull request #${pr.number}`}
            </span>
            <span className="font-mono text-2xs text-txt-faint">#{pr.number}</span>
          </div>
          <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-txt-lo">
            <PullStateBadge state={pr.state} draft={pr.draft} merged={pr.merged} />
            {pr.author ? (
              <span className="inline-flex items-center gap-1.5 font-medium text-txt-mid">
                <Avatar user={{ login: pr.author, avatarUrl: "" }} size={16} />
                {pr.author}
              </span>
            ) : null}
            <BranchFlow head={pr.headRef} base={pr.baseRef} />
            {inGithubStack ? (
              <span
                title="Confirmed GitHub stack membership"
                className="inline-flex items-center gap-1 text-2xs font-medium text-purple-300"
              >
                <IconLayers size={11} />
                {stackNumber ? `Stack #${stackNumber}` : "In a stack"}
                {stack?.position && stack?.size ? ` · ${stack.position} of ${stack.size}` : ""}
              </span>
            ) : inferred ? (
              <span
                title="Inferred from matching branch refs; not a GitHub stack"
                className="inline-flex items-center gap-1 text-2xs font-medium text-major"
              >
                <IconLayers size={11} />
                Inferred chain
              </span>
            ) : null}
            {updated ? (
              <span className="text-2xs text-txt-faint sm:hidden">{updated}</span>
            ) : null}
          </div>
        </div>
        <div className="hidden shrink-0 flex-col items-end gap-1 pt-0.5 text-right sm:flex">
          <span className="text-2xs text-txt-lo" title={pr.updatedAt || pr.createdAt}>
            {updated}
          </span>
          <span className="inline-flex items-center gap-1 text-2xs font-medium text-txt-lo group-hover:text-primary">
            Preview <IconArrowUpRight size={11} />
          </span>
        </div>
      </div>
      <div className="pointer-events-none relative flex flex-wrap items-center gap-x-3 gap-y-1 px-4 pb-3 pt-1 text-xs text-txt-lo sm:px-5">
        <PullRowStats pr={pr} />
      </div>
    </article>
  );
}
