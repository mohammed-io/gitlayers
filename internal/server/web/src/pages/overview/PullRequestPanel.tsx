import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useProjectID } from "../../lib/query";
import { fetchPullManifest, type PullManifest } from "../projects/github-browser-api";
import {
  commitDisplays,
  countLabel,
  formatDateTime,
  membershipLabel,
  membershipIsStack,
  relativeTime,
  shortSha,
} from "../projects/github-browser-model";
import PullHeader from "../projects/PullHeader";
import LazyPullDescription from "../../components/PullDescriptionLazy";
import LazyConversation from "../../components/PullConversation";
import {
  IconArrowUpRight,
  IconChevronDown,
  IconClock,
  IconLayers,
} from "../../ui/icons";

const INITIAL_COMMITS = 8;

/**
 * PR description + commit history for pull-request-backed projects. Reads the
 * stored manifest from the local server (GET /api/pulls/project/{id}); there is
 * no GitHub request here. Non-PR projects get 404 and this renders nothing.
 */
export default function PullRequestPanel() {
  const projectID = useProjectID();
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(true);
  const [showAllCommits, setShowAllCommits] = useState(false);

  const query = useQuery({
    queryKey: ["pull-project", projectID],
    enabled: !!projectID,
    staleTime: 30_000,
    queryFn: ({ signal }) => fetchPullManifest(projectID as string, signal),
  });

  const manifest = query.data;
  if (!manifest || !manifest.pull) return null;

  const pull = manifest.pull;
  const commits = commitDisplays(pull.commits ?? []);
  const visibleCommits = showAllCommits ? commits : commits.slice(0, INITIAL_COMMITS);
  const author = pull.author?.login ?? "";
  const updated = pull.updatedAt || pull.createdAt;
  const stack = manifest.stack;
  const membership = manifest.stackMembership ?? pull.stackMembership;
  const warnings = manifest.warnings ?? [];

  return (
    <section className="mt-6 overflow-hidden rounded-xl border border-ink-600 bg-ink-900/60">
      <div className="px-4 py-3 sm:px-5">
        <PullHeader
          url={pull.url}
          repo={new URL(pull.url).pathname.split("/").slice(1, 3).join("/")}
          number={pull.number}
          title={<h2 className="min-w-0 flex-1 break-words text-lg font-semibold leading-7 tracking-tight text-txt-hi">{pull.title}</h2>}
          action={
            <button type="button" onClick={() => setOpen((value) => !value)} aria-expanded={open} aria-controls="pull-request-panel-body" aria-label={open ? "Collapse pull request" : "Expand pull request"} className="focus-ring inline-flex size-9 shrink-0 items-center justify-center rounded-md text-txt-lo hover:bg-ink-800 hover:text-txt-hi">
              <IconChevronDown size={14} className={open ? "rotate-180" : ""} />
            </button>
          }
          state={pull.state}
          draft={pull.draft}
          merged={pull.merged}
          author={author}
          commits={commits.length || pull.commitsCount}
          base={pull.base?.ref}
          head={pull.head?.ref}
          updated={updated}
          additions={pull.additions}
          deletions={pull.deletions}
          files={pull.changedFiles}
          extra={
            stack ? (
              <span title="Confirmed GitHub stack membership" className="inline-flex items-center gap-1 text-2xs font-medium text-purple-300">
                <IconLayers size={11} />
                Stack #{stack.number}
                {membership?.position && membership?.size ? ` · ${membership.position} of ${membership.size}` : ""}
              </span>
            ) : membershipIsStack(membership) ? (
              <span className="inline-flex items-center gap-1 text-2xs font-medium text-purple-300">
                <IconLayers size={11} />
                {membershipLabel(membership)}
              </span>
            ) : null
          }
        />
      </div>

      {open ? (
        <div
          id="pull-request-panel-body"
          className="flex flex-col border-t border-ink-700 lg:flex-row"
        >
          <div className="min-w-0 flex-1 px-4 py-4 sm:px-5">
            {pull.labels && pull.labels.length > 0 ? (
              <div className="mb-3 flex flex-wrap items-center gap-1.5">
                {pull.labels.map((label) => (
                  <span
                    key={label.name}
                    className="inline-flex items-center rounded border border-ink-600 bg-ink-850 px-1.5 py-px text-2xs text-txt-mid"
                  >
                    {label.name}
                  </span>
                ))}
              </div>
            ) : null}
            <LazyPullDescription
              key={pull.url}
              url={pull.url}
              body={pull.description ?? ""}
              className="mt-0"
              onSaved={(description) =>
                queryClient.setQueryData<PullManifest>(["pull-project", projectID], (old) =>
                  old?.pull ? { ...old, pull: { ...old.pull, description } } : old,
                )
              }
            />
            {projectID ? (
              <div className="mt-4 border-t border-ink-700 pt-4">
                <LazyConversation source={{ kind: "project", projectID }} />
              </div>
            ) : null}
          </div>

          <aside className="min-w-0 border-t border-ink-700 px-4 py-4 sm:px-5 lg:w-[360px] lg:shrink-0 lg:border-l lg:border-t-0 xl:w-[400px]">
            <h3 className="flex items-center gap-2 text-2xs font-semibold uppercase tracking-wide text-txt-faint">
              Commits
              <span className="tabular-nums font-normal tracking-normal">
                {commits.length}
              </span>
            </h3>
            {commits.length === 0 ? (
              <p className="mt-3 text-sm text-txt-lo">No commits were returned for this PR.</p>
            ) : (
              <>
                <ol className="mt-3 flex flex-col pr-1">
                  {visibleCommits.map((commit, index) => {
                    const last = index === visibleCommits.length - 1;
                    const sha = shortSha(commit.sha);
                    return (
                      <li key={commit.sha} className="flex gap-3">
                        <div className="flex w-4 shrink-0 flex-col items-center" aria-hidden="true">
                          <span className="mt-1.5 inline-flex h-2 w-2 rounded-full border border-acc-blue/60 bg-ink-800" />
                          {!last ? <span className="mt-1 w-px flex-1 bg-ink-700" /> : null}
                        </div>
                        <div className="min-w-0 flex-1 pb-4 last:pb-0">
                          <div className="flex items-start justify-between gap-2">
                            <p className="min-w-0 break-words text-xs font-medium leading-5 text-txt-hi">
                              {commit.headline || "(no commit message)"}
                            </p>
                            {commit.url ? (
                              <a
                                href={commit.url}
                                target="_blank"
                                rel="noreferrer noopener"
                                aria-label={`Open commit ${sha} on GitHub`}
                                className="focus-ring inline-flex h-6 w-6 shrink-0 items-center justify-center rounded text-txt-faint hover:bg-ink-800 hover:text-txt-hi"
                              >
                                <IconArrowUpRight size={11} />
                              </a>
                            ) : null}
                          </div>
                          <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-2xs text-txt-lo">
                            <span className="font-mono text-txt-mid">{sha}</span>
                            {commit.author ? <span className="truncate">{commit.author}</span> : null}
                            {commit.date ? (
                              <span
                                className="inline-flex items-center gap-1"
                                title={formatDateTime(commit.date)}
                              >
                                <IconClock size={10} />
                                {relativeTime(commit.date)}
                              </span>
                            ) : null}
                          </div>
                          {commit.body ? (
                            <details className="mt-1 text-2xs text-txt-lo">
                              <summary className="focus-ring inline cursor-pointer select-none rounded hover:text-txt-mid">
                                Commit details
                              </summary>
                              <p className="mt-1 whitespace-pre-wrap break-words leading-5">
                                {commit.body}
                              </p>
                            </details>
                          ) : null}
                        </div>
                      </li>
                    );
                  })}
                </ol>
                {commits.length > INITIAL_COMMITS ? (
                  <button
                    type="button"
                    onClick={() => setShowAllCommits((value) => !value)}
                    className="focus-ring mt-3 inline-flex min-h-9 items-center rounded-md text-xs font-medium text-acc-blue hover:underline"
                  >
                    {showAllCommits
                      ? "Show fewer commits"
                      : `Show all ${commits.length} commits`}
                  </button>
                ) : null}
              </>
            )}
          </aside>
        </div>
      ) : null}

      {open && warnings.length > 0 ? (
        <div className="border-t border-ink-700 px-4 py-2.5 sm:px-5">
          <details className="text-2xs leading-5 text-txt-lo">
            <summary className="focus-ring inline-flex cursor-pointer select-none items-center gap-1.5 rounded text-txt-lo hover:text-txt-mid">
              Read-only code snapshot
              <span className="text-txt-faint">· {countLabel(warnings.length, "note")}</span>
            </summary>
            <ul className="mt-2 flex list-disc flex-col gap-1 pl-4">
              {warnings.map((warning) => (
                <li key={warning}>{warning}</li>
              ))}
            </ul>
          </details>
        </div>
      ) : null}
    </section>
  );
}
