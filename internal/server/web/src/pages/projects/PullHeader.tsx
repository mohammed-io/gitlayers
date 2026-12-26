import type { ReactNode } from "react";
import { IconArrowUpRight } from "../../ui/icons";
import { countLabel, relativeTime } from "./github-browser-model";
import { PullStateBadge } from "./PullBits";
import { Avatar, Branch } from "./PullControls";

/** The one way a pull request introduces itself, on GitHub's page and in a review. */
export default function PullHeader({
  url,
  repo,
  number,
  title,
  action,
  state,
  draft,
  merged,
  author,
  avatarUrl = "",
  commits,
  base,
  head,
  updated,
  additions,
  deletions,
  files,
  extra,
}: {
  url: string;
  repo: string;
  number: number;
  title: ReactNode;
  action?: ReactNode;
  state?: string;
  draft?: boolean;
  merged?: boolean;
  author: string;
  avatarUrl?: string;
  commits: number;
  base?: string;
  head?: string;
  updated?: string;
  additions: number;
  deletions: number;
  files: number;
  extra?: ReactNode;
}) {
  const external = { target: "_blank", rel: "noreferrer noopener" };
  return (
    <>
      <p className="mb-1 flex flex-wrap items-center gap-1.5 text-xs text-txt-lo">
        <a href={`https://github.com/${repo}`} {...external} title="Open repository on GitHub" className="focus-ring rounded hover:text-txt-hi hover:underline">
          {repo}
        </a>
        <a href={url} {...external} title="Open on GitHub" className="focus-ring inline-flex items-center gap-1 rounded font-semibold text-acc-green hover:underline">
          #{number} <IconArrowUpRight size={12} />
        </a>
      </p>
      <div className="flex flex-wrap items-start justify-between gap-3">
        {title}
        {action}
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-x-2 gap-y-1.5 text-xs text-txt-lo">
        <PullStateBadge state={state} draft={draft} merged={merged} />
        {author ? (
          <span className="inline-flex items-center gap-1.5">
            <Avatar user={{ login: author, avatarUrl }} />
            <span className="font-semibold text-txt-mid">{author}</span>
          </span>
        ) : null}
        <span>wants to merge {countLabel(commits, "commit")} into</span>
        <Branch name={base ?? "?"} />
        <span aria-label="from">←</span>
        <Branch name={head ?? "?"} />
        {updated ? <span title={new Date(updated).toLocaleString()}>· updated {relativeTime(updated)}</span> : null}
        <span className="font-mono text-2xs">
          <span className="font-semibold text-acc-green">+{additions}</span>{" "}
          <span className="font-semibold text-crit">−{deletions}</span>
        </span>
        <span>{countLabel(files, "file")}</span>
        {extra}
      </div>
    </>
  );
}
