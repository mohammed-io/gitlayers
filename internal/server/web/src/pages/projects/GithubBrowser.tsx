import { splitSettings } from "../../lib/settings-route";
import { projectsHash } from "../../types";
import {
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type FormEvent,
  type ReactNode,
} from "react";
import { useQuery } from "@tanstack/react-query";
import { navigate } from "../../router";
import {
  githubHashForView,
  githubParamFromHash,
  githubViewFromHash,
  hasActiveFilters,
  parseGithubView,
  pullsViewFor,
  viewInputText,
  viewWithTab,
  withViewChanges,
  type GithubTab,
  type GithubView,
  type PullState,
} from "./github-browser-url";
import {
  pullErrorMessage,
  resolvePulls,
  type PullResolveResult,
} from "./github-browser-api";
import {
  countLabel,
  filterInferredChains,
  filterPullRequests,
  filterStacks,
  inferredChainNumbers,
  membershipIsStack,
} from "./github-browser-model";
import PullListRow from "./PullListRow";
import PullScopeNav from "./PullScopeNav";
import PullPreview from "./PullPreview";
import {
  InferredChainCard,
  StackCard,
  StackSupportNotice,
} from "./StackViews";
import { IconLayers, IconRefresh, IconSearch, IconChevronLeft,
  IconGitPr, IconX } from "../../ui/icons";

function subscribeHash(callback: () => void) {
  window.addEventListener("hashchange", callback);
  return () => window.removeEventListener("hashchange", callback);
}

function hashSnapshot(): string {
  return splitSettings(window.location.hash).base;
}

function historyStateObject(): Record<string, unknown> {
  const state = window.history.state;
  return state && typeof state === "object" ? (state as Record<string, unknown>) : {};
}

const STATE_OPTIONS: Array<{ value: PullState; label: string }> = [
  { value: "open", label: "Open" },
  { value: "closed", label: "Closed" },
  { value: "all", label: "All" },
];

function LoadingState() {
  return (
    <div
      role="status"
      aria-live="polite"
      aria-label="Loading GitHub pull requests"
      className="px-4 py-5 sm:px-5"
    >
      <span className="sr-only">Loading from GitHub…</span>
      <div className="flex flex-col gap-5" aria-hidden="true">
        {[0, 1, 2, 3].map((item) => (
          <div key={item} className="flex items-start gap-3">
            <div className="h-7 w-7 shrink-0 animate-pulse rounded-full bg-muted motion-reduce:animate-none" />
            <div className="min-w-0 flex-1">
              <div className="h-4 w-[min(420px,80%)] animate-pulse rounded bg-muted motion-reduce:animate-none" />
              <div className="mt-2 h-3 w-[min(300px,60%)] animate-pulse rounded bg-muted motion-reduce:animate-none" />
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}

function ErrorState({
  message,
  onRetry,
  retrying,
}: {
  message: string;
  onRetry: () => void;
  retrying: boolean;
}) {
  return (
    <div role="alert" className="flex flex-col items-start gap-3 px-4 py-6 sm:px-5">
      <div className="flex items-start gap-2.5">
        <span className="mt-0.5 shrink-0 text-crit">
          <IconGitPr size={16} />
        </span>
        <div className="min-w-0">
          <p className="text-sm font-medium text-txt-hi">Could not load from GitHub</p>
          <p className="mt-1 break-words text-sm leading-6 text-txt-lo">{message}</p>
        </div>
      </div>
      <button
        type="button"
        onClick={onRetry}
        disabled={retrying}
        className="focus-ring inline-flex min-h-11 items-center gap-1.5 rounded-lg border border-ink-500 px-3 text-xs font-medium text-txt-mid hover:bg-ink-800 hover:text-txt-hi disabled:opacity-60 sm:min-h-9"
      >
        <IconRefresh
          size={13}
          className={retrying ? "animate-spin motion-reduce:animate-none" : ""}
        />
        {retrying ? "Retrying…" : "Try again"}
      </button>
    </div>
  );
}


function InvalidState({ raw }: { raw: string }) {
  return (
    <div role="alert" className="px-4 py-6 sm:px-5">
      <p className="text-sm font-medium text-txt-hi">Unsupported GitHub link</p>
      <p className="mt-1 break-words text-sm leading-6 text-txt-lo">
        Use <code className="font-mono text-xs">github.com/owner/repo/pulls</code>,{" "}
        <code className="font-mono text-xs">…/stacks</code>, or{" "}
        <code className="font-mono text-xs">…/pull/123</code>. Only public github.com URLs are
        supported.
      </p>
      <p className="mt-2 break-all font-mono text-2xs text-txt-faint">{raw}</p>
    </div>
  );
}

function Notices({ notices }: { notices?: string[] }) {
  if (!notices || notices.length === 0) return null;
  return (
    <ul
      role="status"
      className="mb-3 flex flex-col gap-1 rounded-lg border border-ink-700 bg-ink-900/70 px-3 py-2 text-2xs leading-5 text-txt-lo"
    >
      {notices.map((notice) => (
        <li key={notice}>{notice}</li>
      ))}
    </ul>
  );
}

function EmptyResult({
  title,
  children,
  actionLabel,
  onAction,
}: {
  title: string;
  children?: ReactNode;
  actionLabel?: string;
  onAction?: () => void;
}) {
  return (
    <div className="flex flex-col items-center px-4 py-10 text-center sm:px-5">
      <div className="mb-2 text-txt-faint">
        <IconGitPr size={22} />
      </div>
      <h3 className="text-sm font-medium text-txt-hi">{title}</h3>
      {children ? (
        <div className="mt-1.5 max-w-md text-sm leading-6 text-txt-lo">{children}</div>
      ) : null}
      {actionLabel && onAction ? (
        <button
          type="button"
          onClick={onAction}
          className="focus-ring mt-4 inline-flex min-h-11 items-center rounded-lg border border-ink-500 px-3 text-xs font-medium text-txt-mid hover:bg-ink-800 hover:text-txt-hi sm:min-h-9"
        >
          {actionLabel}
        </button>
      ) : null}
    </div>
  );
}

export default function GithubBrowser() {
  const hash = useSyncExternalStore(subscribeHash, hashSnapshot, () => "");
  const rawParam = githubParamFromHash(hash);
  const view = useMemo(() => githubViewFromHash(hash), [hash]);
  const viewIdentity = view
    ? `${view.kind}:${view.repo}:${view.number ?? ""}:${view.stackId ?? ""}`
    : "";

  const browserRef = useRef<HTMLElement | null>(null);
  const skipScrollRef = useRef(true);

  const [input, setInput] = useState(() => (view ? viewInputText(view) : ""));
  const [inputError, setInputError] = useState<string | null>(null);
  const [queryDraft, setQueryDraft] = useState(view?.q ?? "");

  useEffect(() => {
    if (skipScrollRef.current) {
      skipScrollRef.current = false;
      return;
    }
    browserRef.current?.scrollIntoView({ block: "start" });
  }, [viewIdentity]);

  useEffect(() => {
    if (view) setInput(viewInputText(view));
    else setInput(rawParam ?? "");
  }, [viewIdentity, rawParam]);

  useEffect(() => {
    setQueryDraft(view?.q ?? "");
  }, [viewIdentity, view?.q]);

  // "/" focuses the repo/PR input when the browser is on screen, matching
  // GitHub's search shortcut. Ignored while typing in any form control.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "/" || event.metaKey || event.ctrlKey || event.altKey) return;
      const target = event.target as HTMLElement | null;
      if (
        target &&
        (target.closest("input, textarea, select, [contenteditable='true']") ||
          target.isContentEditable)
      ) {
        return;
      }
      const input = document.getElementById("github-url-input");
      if (!input) return;
      event.preventDefault();
      input.focus();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);

  const resolveKey = [
    "pulls-resolve",
    view?.kind,
    view?.repo,
    view?.state,
    view?.page,
    view?.number ?? null,
  ] as const;

  const resolveQuery = useQuery({
    queryKey: resolveKey,
    enabled: !!view,
    staleTime: 30_000,
    queryFn: ({ signal }) => resolvePulls(view as GithubView, signal),
  });

  const result: PullResolveResult | undefined = resolveQuery.data;
  const currentTab: GithubTab = view?.tab ?? "pulls";

  const go = (next: GithubView) => {
    setInputError(null);
    const nextHash = githubHashForView(next);
    if (nextHash === window.location.hash) return;
    navigate(nextHash);
  };

  const submitInput = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const trimmed = input.trim();
    if (!trimmed) {
      setInputError("Enter a GitHub repository, pulls, stacks, or pull request URL.");
      return;
    }
    const next = parseGithubView(trimmed);
    if (!next) {
      setInputError(
        "Use owner/repo, owner/repo/pulls, owner/repo/stacks, or a github.com pull request URL.",
      );
      return;
    }
    setInputError(null);
    const nextHash = githubHashForView(next);
    if (nextHash === window.location.hash) {
      void resolveQuery.refetch();
    } else {
      navigate(nextHash);
    }
  };

  const selectTab = (tab: GithubTab) => {
    if (!view) return;
    if (tab === currentTab && view.kind !== "pull") return;
    if (tab === "pulls") {
      if (view.kind === "pull") backToPulls(view);
      else go(pullsViewFor(view));
      return;
    }
    go(viewWithTab(view, tab));
  };

  const openPr = (current: GithubView, number: number) => {
    const target: GithubView = {
      ...current,
      kind: "pull",
      number,
      tab: current.tab === "stacks" ? "stacks" : "pulls",
      stackId: undefined,
    };
    const targetHash = githubHashForView(target);
    const from = window.location.hash;
    if (targetHash === from) return;
    navigate(targetHash);
    // Remember where the preview was opened from so "Back" restores the
    // filtered list/stack tab without relying on external history.
    try {
      window.history.replaceState({ ...historyStateObject(), lrReturnHash: from }, "");
    } catch {
      // History state is best-effort.
    }
  };

  const backToPulls = (current: GithubView) => {
    const state = historyStateObject();
    if (typeof state.lrReturnHash === "string" && state.lrReturnHash) {
      window.history.back();
      return;
    }
    go(pullsViewFor(current));
  };

  const applyQuery = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!view) return;
    go(withViewChanges(view, { q: queryDraft.trim() }));
  };

  const clearFilters = () => {
    if (!view) return;
    setQueryDraft("");
    go(
      withViewChanges(view, {
        q: "",
        state: "open",
        base: "",
        head: "",
        sort: "",
        direction: "",
        scope: "",
      }),
    );
  };

  const changeState = (state: PullState) => {
    if (!view || view.state === state) return;
    go(withViewChanges(view, { state }));
  };

  const changeBase = (base: string) => {
    if (!view) return;
    go(withViewChanges(view, { base }));
  };

  const changeHead = (head: string) => {
    if (!view) return;
    go(withViewChanges(view, { head }));
  };

  const refresh = () => {
    if (!view || resolveQuery.isFetching) return;
    void resolveQuery.refetch();
  };

  const activeFilters = view ? hasActiveFilters(view) : false;

  const stackCount = result && result.kind !== "pull" ? (result.stacks ?? []).length : null;
  const chainCount = result && result.kind !== "pull" ? (result.inferredChains ?? []).length : 0;

  const stackSupport = result && result.kind !== "pull" ? result.stackSupport : undefined;
  const rawPulls = result?.pullRequests ?? [];
  const rawStacks = result?.stacks ?? [];
  const rawChains = result?.inferredChains ?? [];

  return (
    <section
      ref={browserRef}
      aria-label="GitHub pull requests"
      className={view ? "min-h-full" : "overflow-hidden rounded-xl border border-ink-600 bg-ink-900/60"}
    >
      {!view ? (
      <div className="border-b border-ink-700 px-3 py-3">
        <h2 id="github-browser-heading" className="sr-only">GitHub pull requests</h2>
        <form onSubmit={submitInput} noValidate className="flex flex-col gap-2 sm:flex-row">
          <label htmlFor="github-url-input" className="sr-only">
            GitHub repository, pulls, stacks, or pull request URL
          </label>
          <div className="relative min-w-0 flex-1">
            <span
              aria-hidden="true"
              className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-txt-faint"
            >
              <IconSearch size={15} />
            </span>
            <input
              id="github-url-input"
              type="text"
              value={input}
              onChange={(event) => {
                setInput(event.target.value);
                if (inputError) setInputError(null);
              }}
              placeholder="owner/repo, owner/repo/stacks, or github.com/owner/repo/pull/123"
              autoComplete="off"
              autoCapitalize="off"
              spellCheck={false}
              inputMode="url"
              aria-invalid={inputError ? true : undefined}
              aria-describedby={inputError ? "github-url-error" : undefined}
              className="focus-ring h-11 w-full min-w-0 rounded-lg border border-ink-500 bg-ink-950 pl-9 pr-3 text-base text-txt-hi placeholder:text-txt-faint sm:h-10 sm:text-sm"
            />
          </div>
          <button
            type="submit"
            disabled={!input.trim()}
            className="focus-ring inline-flex min-h-11 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-[#62dfaa] px-4 text-sm font-semibold text-[#10281f] transition-colors hover:bg-[#7ce8bc] disabled:cursor-not-allowed disabled:opacity-50 sm:min-h-10"
          >
            <IconSearch size={14} />
            Browse
          </button>
        </form>
        {inputError ? (
          <p id="github-url-error" role="alert" className="mt-2 text-xs leading-5 text-crit">
            {inputError}
          </p>
        ) : null}
      </div>
      ) : null}

      {view ? (
        <div className="flex items-center justify-between gap-2 border-b border-ink-700 bg-ink-950/40 px-1 sm:px-2">
          <a href={projectsHash()} aria-label="All projects" title="All projects" className="focus-ring inline-flex size-11 shrink-0 items-center justify-center rounded-md text-txt-lo hover:bg-ink-800 hover:text-txt-hi sm:size-9">
            <IconChevronLeft size={14} />
          </a>
          {view.kind === "pull" ? (
          <div role="tablist" aria-label="GitHub browser view" className="mr-auto flex min-w-0">
            {([
              { id: "pulls" as const, label: "Pull requests", count: null },
              { id: "stacks" as const, label: "Stacks", count: stackCount },
            ]).map((tab) => {
              const active = currentTab === tab.id;
              return (
                <button
                  key={tab.id}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => selectTab(tab.id)}
                  className={`focus-ring relative inline-flex min-h-11 items-center gap-1.5 px-3 text-sm font-medium transition-colors sm:min-h-10 ${
                    active ? "text-txt-hi" : "text-txt-lo hover:text-txt-mid"
                  }`}
                >
                  {tab.label}
                  {tab.count != null ? (
                    <span
                      className="tabular-nums text-2xs font-normal text-txt-faint"
                      title={chainCount ? `${tab.count} GitHub stacks, ${chainCount} inferred from branches` : `${tab.count} GitHub stacks`}
                    >
                      {tab.count}
                      {chainCount ? (
                        <>
                          {" + "}
                          <span className="text-[#efbd6b]">{chainCount}</span>
                          <span className="sr-only"> inferred</span>
                        </>
                      ) : null}
                    </span>
                  ) : null}
                  {active ? (
                    <span
                      aria-hidden="true"
                      className="absolute inset-x-2 bottom-0 h-0.5 rounded-full bg-acc-blue"
                    />
                  ) : null}
                </button>
              );
            })}
          </div>
          ) : (
            <a href={`https://github.com/${view.repo}`} target="_blank" rel="noreferrer noopener" className="focus-ring mr-auto rounded text-xs text-txt-lo hover:text-txt-hi hover:underline">{view.repo}</a>
          )}
          <button
            type="button"
            onClick={refresh}
            disabled={resolveQuery.isFetching}
            aria-label="Refresh from GitHub"
            title="Refresh from GitHub"
            className="focus-ring inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-txt-lo hover:bg-ink-800 hover:text-txt-hi disabled:cursor-wait disabled:opacity-60 sm:h-9 sm:w-9"
          >
            <IconRefresh
              size={14}
              className={
                resolveQuery.isFetching ? "animate-spin motion-reduce:animate-none" : ""
              }
            />
          </button>
        </div>
      ) : null}

      <div className={view && view.kind !== "pull" ? "flex flex-col md:flex-row" : ""}>
      {view && view.kind !== "pull" ? (
        <PullScopeNav
          view={view}
          counts={result?.counts}
          onScope={(scope) => go(withViewChanges({ ...view, tab: "pulls" }, { scope, page: 1 }))}
          onStacks={() => selectTab("stacks")}
          stackCount={stackCount}
          chainCount={chainCount}
        />
      ) : null}
      <div className="min-w-0 flex-1">
      {view && view.kind !== "pull" ? (
        <div className="border-b border-ink-700 px-4 py-3 sm:px-5">
          <div className="flex flex-col gap-2 lg:flex-row lg:items-center">
            <form onSubmit={applyQuery} className="relative min-w-0 flex-1">
              <span
                aria-hidden="true"
                className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-txt-faint"
              >
                <IconSearch size={13} />
              </span>
              <label htmlFor="github-filter-input" className="sr-only">
                Filter pull requests
              </label>
              <input
                id="github-filter-input"
                type="text"
                value={queryDraft}
                onChange={(event) => setQueryDraft(event.target.value)}
                placeholder={
                  view.tab === "stacks"
                    ? "Filter stacks and pull requests (author:, base:, head:, is:draft)"
                    : "Filter pull requests (is:open, author:, base:, head:, or text)"
                }
                autoComplete="off"
                spellCheck={false}
                className="focus-ring h-11 w-full rounded-lg border border-ink-600 bg-ink-950 pl-8 pr-11 text-base text-txt-hi placeholder:text-txt-faint sm:h-9 sm:pr-8 sm:text-xs"
              />
              {queryDraft || activeFilters ? (
                <button
                  type="button"
                  onClick={clearFilters}
                  aria-label="Clear search and filters"
                  className="focus-ring absolute right-0 top-0 inline-flex h-11 w-11 items-center justify-center rounded-md text-txt-lo hover:text-txt-hi sm:right-0.5 sm:top-1/2 sm:h-8 sm:w-8 sm:-translate-y-1/2"
                >
                  <IconX size={12} />
                </button>
              ) : null}
            </form>

            <div className="flex flex-wrap items-center gap-2">
              <div
                role="group"
                aria-label="Pull request state"
                className="inline-flex rounded-lg border border-ink-600 bg-ink-950 p-0.5"
              >
                {STATE_OPTIONS.map((option) => (
                  <button
                    key={option.value}
                    type="button"
                    aria-pressed={view.state === option.value}
                    onClick={() => changeState(option.value)}
                    className={`focus-ring inline-flex min-h-11 items-center rounded-md px-2.5 text-xs font-medium transition-colors sm:min-h-8 ${
                      view.state === option.value
                        ? "bg-ink-700 text-txt-hi"
                        : "text-txt-lo hover:text-txt-hi"
                    }`}
                  >
                    {option.label}
                    {option.value !== "all" && result?.counts ? (
                      <span className="ml-1.5 tabular-nums text-txt-lo">{result.counts[option.value as "open" | "closed"]}</span>
                    ) : null}
                  </button>
                ))}
              </div>

            </div>
          </div>

          {view.base || view.head ? (
            <div className="mt-2 flex flex-wrap items-center gap-2">
              {view.base ? (
                <button
                  type="button"
                  onClick={() => changeBase("")}
                  aria-label={`Remove base branch filter ${view.base}`}
                  className="focus-ring inline-flex min-h-9 items-center gap-1.5 rounded-md border border-ink-600 bg-ink-900 px-2 text-2xs text-txt-mid hover:border-ink-500 hover:text-txt-hi"
                >
                  base: <span className="font-mono text-txt-hi">{view.base}</span>
                  <IconX size={10} />
                </button>
              ) : null}
              {view.head ? (
                <button
                  type="button"
                  onClick={() => changeHead("")}
                  aria-label={`Remove head branch filter ${view.head}`}
                  className="focus-ring inline-flex min-h-9 items-center gap-1.5 rounded-md border border-ink-600 bg-ink-900 px-2 text-2xs text-txt-mid hover:border-ink-500 hover:text-txt-hi"
                >
                  head: <span className="font-mono text-txt-hi">{view.head}</span>
                  <IconX size={10} />
                </button>
              ) : null}
            </div>
          ) : null}
        </div>
      ) : null}

      {!view ? (
        rawParam ? (
          <InvalidState raw={rawParam} />
        ) : (
          null
        )
      ) : resolveQuery.isPending ? (
        <LoadingState />
      ) : resolveQuery.isError ? (
        <ErrorState
          message={pullErrorMessage(resolveQuery.error)}
          onRetry={() => void resolveQuery.refetch()}
          retrying={resolveQuery.isFetching}
        />
      ) : result ? (
        view.kind === "pull" ? (
          <PullPreview
            resolve={result}
            view={view}
            onSelectPr={(number) => openPr(view, number)}
          />
        ) : view.tab === "stacks" ? (
          <div className="px-4 py-4 sm:px-5">
            <Notices notices={result.notices} />
            <StackSupportNotice
              support={stackSupport}
              hasInferred={filterInferredChains(rawChains, view.q).length > 0}
            />

            {rawStacks.length === 0 && rawChains.length === 0 ? (
              <EmptyResult
                title="No stacks in this repository"
                actionLabel="Browse pull requests"
                onAction={() => selectTab("pulls")}
              >
                GitHub did not return any confirmed stacks or branch-based chains for this
                repository. You can still browse every pull request.
              </EmptyResult>
            ) : (
              (() => {
                const stacks = filterStacks(rawStacks, view.q);
                const chains = filterInferredChains(rawChains, view.q);
                if (stacks.length === 0 && chains.length === 0) {
                  return (
                    <EmptyResult
                      title="No stacks match these filters"
                      actionLabel="Clear filters"
                      onAction={clearFilters}
                    >
                      Try a different filter or clear the current one.
                    </EmptyResult>
                  );
                }
                return (
                  <div className="flex flex-col gap-5">
                    {stacks.length > 0 ? (
                      <section aria-label="GitHub stacks">
                        <h3 className="mb-2 flex items-center gap-2 text-2xs font-semibold uppercase tracking-wide text-txt-faint">
                          <IconLayers size={12} />
                          GitHub stacks
                          <span className="tabular-nums font-normal">{stacks.length}</span>
                        </h3>
                        <div className="flex flex-col gap-2.5">
                          {stacks.map((stack) => (
                            <StackCard
                              key={`${stack.number}-${stack.id ?? ""}`}
                              stack={stack}
                              highlight={
                                view.stackId != null &&
                                (String(stack.id ?? "") === view.stackId ||
                                  String(stack.number) === view.stackId)
                              }
                              onSelectPr={(number) => openPr(view, number)}
                            />
                          ))}
                        </div>
                      </section>
                    ) : (
                      <p className="text-xs leading-5 text-txt-lo">
                        {view.q.trim()
                          ? "No confirmed GitHub stacks match the filter."
                          : "No confirmed GitHub stacks in this repository."}
                      </p>
                    )}

                    {chains.length > 0 ? (
                      <section aria-label="Inferred chains">
                        <h3 className="mb-2 flex items-center gap-2 text-2xs font-semibold uppercase tracking-wide text-txt-faint">
                          <IconLayers size={12} />
                          Inferred chains
                          <span className="tabular-nums font-normal">{chains.length}</span>
                          <span className="font-normal normal-case text-major">
                            not confirmed by GitHub
                          </span>
                        </h3>
                        <div className="flex flex-col gap-2.5">
                          {chains.map((chain, index) => (
                            <InferredChainCard
                              key={`${chain.kind}-${chain.pullRequests[0]?.number ?? index}`}
                              chain={chain}
                              index={index}
                              onSelectPr={(number) => openPr(view, number)}
                            />
                          ))}
                        </div>
                      </section>
                    ) : null}
                  </div>
                );
              })()
            )}
          </div>
        ) : (
          (() => {
            const filtered = filterPullRequests(rawPulls, {
              q: view.q,
              state: view.state,
              base: view.base,
              head: view.head,
              sort: view.sort,
              direction: view.direction,
            });
            const inferred = inferredChainNumbers(rawChains);
            const perPage = result.pagination?.perPage ?? 100;
            const hasNext = rawPulls.length >= perPage;
            return (
              <div>

                <div className="px-4 pt-3 sm:px-5">
                  <Notices notices={result.notices} />
                </div>

                {filtered.pulls.length === 0 ? (
                  activeFilters || rawPulls.length > 0 ? (
                    <EmptyResult
                      title="No pull requests match these filters"
                      actionLabel="Clear filters"
                      onAction={clearFilters}
                    >
                      {rawPulls.length === 0
                        ? `No ${view.state === "all" ? "" : `${view.state} `}pull requests are accessible in ${view.repo}.`
                        : `None of the ${countLabel(rawPulls.length, "pull request")} on this page match the current filter.`}
                    </EmptyResult>
                  ) : (
                    <EmptyResult
                      title="No pull requests found"
                      actionLabel={view.state === "open" ? "Show all states" : undefined}
                      onAction={view.state === "open" ? () => changeState("all") : undefined}
                    >
                      There are no accessible pull requests in {view.repo} for this view.
                    </EmptyResult>
                  )
                ) : (
                  <div className="divide-y divide-ink-700 border-t border-ink-700">
                    {filtered.pulls.map((pr) => (
                      <PullListRow
                        key={pr.number}
                        pr={pr}
                        inferred={!membershipIsStack(pr.stack) && inferred.has(pr.number)}
                        onSelect={() => openPr(view, pr.number)}
                      />
                    ))}
                  </div>
                )}

                {rawPulls.length > 0 ? (
                  <div className="flex flex-wrap items-center justify-between gap-3 border-t border-ink-700 px-4 py-3 sm:px-5">
                    <span className="text-2xs text-txt-lo">
                      Page <span className="tabular-nums text-txt-mid">{view.page}</span>
                      {filtered.pulls.length !== rawPulls.length
                        ? ` · showing ${filtered.pulls.length} of ${rawPulls.length} on this page`
                        : ""}
                    </span>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        disabled={view.page <= 1}
                        onClick={() => go(withViewChanges(view, { page: view.page - 1 }))}
                        className="focus-ring inline-flex min-h-11 items-center rounded-lg border border-ink-500 px-3 text-xs font-medium text-txt-mid hover:bg-ink-800 hover:text-txt-hi disabled:cursor-not-allowed disabled:opacity-40 sm:min-h-9"
                      >
                        Previous
                      </button>
                      <button
                        type="button"
                        disabled={!hasNext}
                        onClick={() => go(withViewChanges(view, { page: view.page + 1 }))}
                        className="focus-ring inline-flex min-h-11 items-center rounded-lg border border-ink-500 px-3 text-xs font-medium text-txt-mid hover:bg-ink-800 hover:text-txt-hi disabled:cursor-not-allowed disabled:opacity-40 sm:min-h-9"
                      >
                        Next
                      </button>
                    </div>
                  </div>
                ) : null}
              </div>
            );
          })()
        )
      ) : null}
      </div>
      </div>
    </section>
  );
}
