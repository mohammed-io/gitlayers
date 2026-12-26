import { useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { navigate } from "../../router";
import { routeToHash } from "../../types";
import { keys } from "../../lib/query";
import LazyPullDescription from "../../components/PullDescriptionLazy";
import LazyConversation, { type ConversationFilter } from "../../components/PullConversation";
import PullComposer from "./PullComposer";
import PullJobProgress from "./PullJobProgress";
import {
  openPull,
  type PullJobStep,
  pullErrorMessage,
  type PullResolveResult,
} from "./github-browser-api";
import type { GithubView } from "./github-browser-url";
import { countLabel } from "./github-browser-model";
import PullHeader from "./PullHeader";
import { usePullAction, usePullDetail } from "../../lib/pull-detail";
import { CopyCommand, PullTitle } from "./PullControls";
import PullSidebar from "./PullSidebar";
import PullMergeCard, { PullMergeLoading } from "./PullMergeCard";
import {
  InferredChainCard,
  StackCard,
  StackSupportNotice,
} from "./StackViews";
import {
  IconArrowUpRight,
  IconChevronDown,
  IconLayers,
  IconSpinner,
} from "../../ui/icons";

export default function PullPreview({
  resolve,
  view,
  onSelectPr,
}: {
  resolve: PullResolveResult;
  view: GithubView;
  onSelectPr: (number: number) => void;
}) {
  const queryClient = useQueryClient();
  const [opening, setOpening] = useState(false);
  const [steps, setSteps] = useState<PullJobStep[]>([]);
  const abort = useRef<AbortController | null>(null);
  const [filter, setFilter] = useState<ConversationFilter>("all");
  const showComments = () =>
    document.getElementById("pull-comments")?.scrollIntoView({
      behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth",
    });
  const [error, setError] = useState<string | null>(null);
  const pull = resolve.pull;
  const url = pull ? pull.url || `https://github.com/${view.repo}/pull/${pull.number}` : "";
  const detail = usePullDetail(url);
  const action = usePullAction(url);

  if (!pull) {
    return (
      <div role="alert" className="px-4 py-8 text-center text-sm text-txt-mid sm:px-5">
        Pull request #{view.number ?? "?"} could not be loaded.
      </div>
    );
  }

  const onOpen = () => {
    if (opening) return;
    setOpening(true);
    setError(null);
    abort.current = new AbortController();
    void openPull(url, setSteps, abort.current.signal)
      .then(async (result) => {
        await queryClient.invalidateQueries({ queryKey: keys.projects });
        navigate(routeToHash({ name: "overview", projectID: result.project.id }));
      })
      .catch((err: unknown) => {
        if (!abort.current?.signal.aborted) setError(pullErrorMessage(err));
        setSteps([]);
        setOpening(false);
      });
  };

  const author = pull.author?.login ?? "";
  const updated = pull.updatedAt || pull.createdAt;
  const stackMembership = resolve.stackMembership ?? pull.stackMembership;
  const inferred = resolve.inferredChain;

  const info = detail.data;
  const commits = info?.commits ?? (pull.commitsCount || pull.commits.length);

  return (
    <div className="mx-auto w-full max-w-[1180px] px-4 py-4">
      <header className="border-b border-ink-700 pb-3">
        <PullHeader
          url={url}
          repo={view.repo}
          number={pull.number}
          title={
            <PullTitle
            title={info?.title || pull.title || `Pull request #${pull.number}`}
            canEdit={!!info?.canWrite}
            pending={action.isPending}
            onSave={(title) => action.mutate({ action: "set-title", title })}
          />
          }
          action={
            <button type="button" onClick={onOpen} disabled={opening} title="Opens a local snapshot of the PR diff for review by layer or file" className="focus-ring inline-flex min-h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-[#62dfaa] px-4 text-sm font-semibold text-[#10281f] hover:bg-[#7ce8bc] disabled:cursor-wait disabled:opacity-70">
            {opening ? (<><IconSpinner size={14} /> Preparing snapshot…</>) : (<>Open in letsreview <IconArrowUpRight size={13} /></>)}
          </button>
          }
          state={info?.state ?? pull.state}
          draft={info?.isDraft ?? pull.draft}
          merged={info ? info.state === "merged" : pull.merged}
          author={author}
          avatarUrl={info?.author.avatarUrl}
          commits={commits}
          base={pull.base?.ref ?? info?.baseRef}
          head={pull.head?.ref ?? info?.headRef}
          updated={updated}
          additions={pull.additions}
          deletions={pull.deletions}
          files={pull.changedFiles}
          extra={pull.crossFork ? <span className="text-txt-mid">Cross-fork</span> : null}
        />
      </header>

      {error ? (
        <div role="alert" className="mt-3 rounded-lg border border-crit/40 bg-crit/10 px-3 py-2.5 text-xs leading-5 text-txt-hi">{error}</div>
      ) : null}
      {steps.length ? <PullJobProgress steps={steps} onCancel={() => abort.current?.abort()} /> : null}
      {action.data?.revertUrl ? (
        <p role="status" className="mt-3 text-xs text-txt-mid">
          Revert pull request opened: <a href={action.data.revertUrl} target="_blank" rel="noreferrer noopener" className="focus-ring rounded text-acc-blue hover:underline">view it on GitHub</a>
        </p>
      ) : null}
      {action.isError ? (
        <div role="alert" className="mt-3 rounded-lg border border-crit/40 bg-crit/10 px-3 py-2.5 text-xs leading-5 text-txt-hi">
          GitHub did not accept the change: {action.error.message}
        </div>
      ) : null}

      <div className="mt-4 flex flex-col gap-6 lg:flex-row">
        <div className="min-w-0 flex-1">
          {info ? (
            <PullMergeCard url={url} pull={info} run={action.mutate} pending={action.isPending} onShowComments={showComments} />
          ) : (
            <PullMergeLoading error={detail.error?.message} retry={() => void detail.refetch()} />
          )}

      {resolve.stack || inferred ? (
        <details className="group mt-4 rounded-lg border border-ink-700 bg-ink-900">
          <summary className="focus-ring flex min-h-11 cursor-pointer list-none items-center gap-2 rounded-lg px-4 text-xs hover:bg-ink-800 [&::-webkit-details-marker]:hidden">
            <IconLayers size={13} className={resolve.stack ? "text-purple-300" : "text-major"} />
            <span className="font-semibold text-txt-hi">
              {resolve.stack ? `Stack #${resolve.stack.number}` : "Inferred chain"}
            </span>
            <span className="text-txt-lo">
              {resolve.stack
                ? stackMembership?.position && stackMembership.size
                  ? `${stackMembership.position} of ${stackMembership.size}`
                  : countLabel(resolve.stack.pullRequests?.length ?? 0, "pull request")
                : "Not a GitHub stack"}
            </span>
            <IconChevronDown size={12} className="ml-auto -rotate-90 text-txt-lo group-open:rotate-0" />
          </summary>
          <div className="border-t border-ink-700 [&>article]:rounded-none [&>article]:border-0">
            {resolve.stack ? (
              <StackCard stack={resolve.stack} onSelectPr={onSelectPr} bare />
            ) : inferred ? (
              <InferredChainCard chain={inferred} index={0} onSelectPr={onSelectPr} bare />
            ) : null}
          </div>
        </details>
      ) : null}
      <LazyPullDescription
        key={pull.url || `${view.repo}#${pull.number}`}
        url={pull.url || `https://github.com/${view.repo}/pull/${pull.number}`}
        body={pull.description ?? ""}
      />

          <section id="pull-comments" aria-label="Comments" className="mt-6 flex scroll-mt-4 flex-col gap-3 border-t border-ink-700 pt-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-base font-semibold text-txt-hi">Comments</h3>
              <div role="group" aria-label="Show comments" className="flex rounded-md border border-ink-600 p-0.5">
                {(["all", "unresolved", "mine"] as const).map((value) => (
                  <button key={value} type="button" aria-pressed={filter === value} onClick={() => setFilter(value)} className={`focus-ring min-h-8 rounded px-3 text-xs capitalize ${filter === value ? "bg-ink-700 text-txt-hi" : "text-txt-lo hover:text-txt-hi"}`}>
                    {value}
                  </button>
                ))}
              </div>
            </div>
            {info?.locked ? <p className="text-xs text-txt-lo">This conversation is locked.</p> : null}
            <PullComposer
              url={url}
              pending={action.isPending}
              canClose={!!info?.canWrite && info.state === "open"}
              run={(next, done) => action.mutate(next, { onSuccess: done })}
            />
            {/* Asked for after the description, so it never delays the page. */}
            {info ? <LazyConversation source={{ kind: "url", url }} filter={filter} viewer={info.viewerLogin} /> : null}
          </section>


      {resolve.stackMembership?.status === "unavailable" ? (
        <div className="mt-3">
          <StackSupportNotice support={resolve.stackSupport} hasInferred={!!inferred} />
        </div>
      ) : null}

      {resolve.notices && resolve.notices.length > 0 ? (
        <ul className="mt-3 flex flex-col gap-1 rounded-lg border border-ink-700 bg-ink-900/60 px-3 py-2 text-2xs leading-5 text-txt-lo">
          {resolve.notices.map((notice) => (
            <li key={notice}>{notice}</li>
          ))}
        </ul>
      ) : null}

        </div>
        <div className="flex min-w-0 flex-col lg:sticky lg:top-3 lg:max-h-[calc(100dvh-6rem)] lg:w-64 lg:shrink-0 lg:self-start lg:overflow-y-auto lg:px-2">
          <div className="flex flex-col gap-2 border-b border-ink-700 pb-3">
            <CopyCommand command={`gh pr checkout ${pull.number}`} />
          </div>
        {info ? (
          <PullSidebar url={url} pull={info} run={action.mutate} pending={action.isPending} onShowComments={showComments} />
        ) : (
          <div className="py-3 text-xs text-txt-lo">
            {detail.isError ? "Reviewers and labels are unavailable." : "Loading reviewers and labels…"}
          </div>
        )}
        </div>
      </div>
    </div>
  );
}
