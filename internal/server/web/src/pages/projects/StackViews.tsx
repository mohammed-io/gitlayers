import { useEffect, useRef } from "react";
import type { InferredChain, PullStack, PullStackEntry, StackSupport } from "./github-browser-api";
import { countLabel } from "./github-browser-model";
import { PullStateBadge } from "./PullBits";
import { IconArrowUpRight, IconLayers } from "../../ui/icons";

function AlertIcon() {
  return (
    <svg
      width="15"
      height="15"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className="mt-0.5 shrink-0 text-major"
    >
      <path d="M12 3 2.5 20h19L12 3Z" />
      <path d="M12 9v5" />
      <circle cx="12" cy="17" r="0.5" fill="currentColor" />
    </svg>
  );
}

function EntryRow({
  entry,
  index,
  total,
  inferred,
  onSelectPr,
}: {
  entry: PullStackEntry;
  index: number;
  total: number;
  inferred?: boolean;
  onSelectPr: (number: number) => void;
}) {
  const last = index === total - 1;
  const merged = entry.state?.toLowerCase() === "closed" && !!entry.mergedAt;
  return (
    <li className="flex gap-3 px-3 sm:px-4">
      <div className="flex w-5 shrink-0 flex-col items-center" aria-hidden="true">
        <span
          className={`mt-3 inline-flex h-5 w-5 items-center justify-center rounded-full border text-[10px] font-semibold tabular-nums ${
            inferred
              ? "border-major/40 bg-ink-850 text-major"
              : "border-ink-500 bg-ink-800 text-txt-mid"
          }`}
        >
          {entry.position || index + 1}
        </span>
        {!last ? <span className="mt-1 w-px flex-1 bg-ink-600" /> : null}
      </div>
      <button
        type="button"
        onClick={() => onSelectPr(entry.number)}
        aria-label={`Open pull request #${entry.number} ${entry.title ?? ""}`.trim()}
        className="focus-ring group flex min-h-11 min-w-0 flex-1 flex-wrap items-start justify-between gap-x-3 gap-y-1.5 rounded-md px-1.5 py-2 text-left transition-colors hover:bg-ink-800/70 sm:min-h-0"
      >
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
            <span className="font-mono text-2xs text-txt-faint">#{entry.number}</span>
            <span className="min-w-0 break-words text-sm font-medium leading-5 text-txt-hi group-hover:text-primary">
              {entry.title || `Pull request #${entry.number}`}
            </span>
          </div>
          <div className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-2xs text-txt-lo">
            <PullStateBadge
              state={entry.state}
              draft={entry.draft}
              merged={merged}
              className="text-2xs"
            />
            {entry.author ? <span className="truncate">{entry.author}</span> : null}
            {entry.headRef ? (
              <span className="max-w-[14rem] truncate font-mono text-txt-lo" title="Head branch">
                {entry.headRef}
              </span>
            ) : null}
          </div>
        </div>
        <span className="mt-0.5 hidden shrink-0 items-center gap-1 text-2xs text-txt-faint group-hover:text-primary sm:inline-flex">
          Preview <IconArrowUpRight size={11} />
        </span>
      </button>
    </li>
  );
}

export function StackCard({
  stack,
  onSelectPr,
  highlight = false,
  bare = false,
}: {
  stack: PullStack;
  onSelectPr: (number: number) => void;
  highlight?: boolean;
  /** The surrounding disclosure already names the stack. */
  bare?: boolean;
}) {
  const ref = useRef<HTMLElement | null>(null);
  useEffect(() => {
    if (highlight) ref.current?.scrollIntoView({ block: "nearest" });
  }, [highlight]);

  const entries = stack.pullRequests ?? [];
  return (
    <article
      ref={ref}
      id={`stack-${stack.number}`}
      className={`overflow-hidden rounded-lg border bg-ink-850/70 ${
        highlight ? "border-acc-blue/60" : "border-ink-600"
      }`}
    >
      {bare ? null : (
      <header className="flex flex-wrap items-center gap-x-2.5 gap-y-1.5 border-b border-ink-700 px-3 py-2.5 sm:px-4">
        <h3 className="inline-flex items-center gap-1.5 text-sm font-semibold text-txt-hi">
          <IconLayers size={14} className="text-purple-300" />
          Stack #{stack.number}
        </h3>
        <span className="text-2xs font-medium text-purple-300">GitHub stack</span>
        <span className="text-2xs text-txt-faint" title="This is a confirmed GitHub stack">
          confirmed
        </span>
        {stack.baseRef ? (
          <span className="min-w-0 truncate font-mono text-2xs text-txt-lo" title="Base branch">
            on {stack.baseRef}
          </span>
        ) : null}
        <span
          className={`text-2xs font-medium ${stack.open ? "text-acc-green" : "text-txt-lo"}`}
        >
          {stack.open ? "Open" : "Closed"}
        </span>
        <span className="ml-auto flex shrink-0 items-center gap-2.5 text-2xs text-txt-lo">
          <span>{countLabel(entries.length, "pull request")}</span>
          <span className="hidden text-txt-faint sm:inline" title="Stack order, bottom to top">
            bottom → top
          </span>
          {stack.url ? (
            <a
              href={stack.url}
              target="_blank"
              rel="noreferrer noopener"
              aria-label={`Open stack #${stack.number} on GitHub`}
              className="focus-ring inline-flex h-7 w-7 items-center justify-center rounded-md text-txt-lo hover:bg-ink-700 hover:text-txt-hi"
            >
              <IconArrowUpRight size={13} />
            </a>
          ) : null}
        </span>
      </header>
      )}
      {entries.length === 0 ? (
        <p className="px-4 py-3 text-xs text-txt-lo">No pull requests in this stack.</p>
      ) : (
        <ol className="flex flex-col pb-2 pt-2">
          {entries.map((entry, index) => (
            <EntryRow
              key={entry.number}
              entry={entry}
              index={index}
              total={entries.length}
              onSelectPr={onSelectPr}
            />
          ))}
        </ol>
      )}
    </article>
  );
}

export function InferredChainCard({
  chain,
  index,
  onSelectPr,
  bare = false,
}: {
  chain: InferredChain;
  index: number;
  onSelectPr: (number: number) => void;
  bare?: boolean;
}) {
  const entries = chain.pullRequests ?? [];
  return (
    <article className="overflow-hidden rounded-lg border border-dashed border-ink-500 bg-ink-900/50">
      {bare ? null : (
      <header className="flex flex-wrap items-center gap-x-2.5 gap-y-1.5 border-b border-ink-700/80 px-3 py-2.5 sm:px-4">
        <h3 className="inline-flex items-center gap-1.5 text-sm font-semibold text-txt-hi">
          <IconLayers size={14} className="text-major" />
          Inferred chain {index + 1}
        </h3>
        <span className="inline-flex items-center rounded border border-major/40 bg-major/10 px-1.5 py-px text-2xs font-medium text-major">
          Not a GitHub stack
        </span>
        {chain.baseRef ? (
          <span className="min-w-0 truncate font-mono text-2xs text-txt-lo" title="Bottom base branch">
            on {chain.baseRef}
          </span>
        ) : null}
        <span className="ml-auto text-2xs text-txt-lo">
          {countLabel(entries.length, "pull request")}
        </span>
      </header>
      )}
      <p className="border-b border-ink-700/60 px-3 py-2 text-xs leading-5 text-txt-lo sm:px-4">
        {chain.reason ||
          "Inferred from matching base and head branch refs in this repository. GitHub did not confirm this as a stack."}
      </p>
      {entries.length === 0 ? (
        <p className="px-4 py-3 text-xs text-txt-lo">No pull requests in this chain.</p>
      ) : (
        <ol className="flex flex-col pb-2 pt-2">
          {entries.map((entry, entryIndex) => (
            <EntryRow
              key={entry.number}
              entry={entry}
              index={entryIndex}
              total={entries.length}
              inferred
              onSelectPr={onSelectPr}
            />
          ))}
        </ol>
      )}
    </article>
  );
}

export function StackSupportNotice({
  support,
  hasInferred,
}: {
  support?: StackSupport | null;
  hasInferred?: boolean;
}) {
  if (!support || support.status === "supported") return null;
  if (support.status !== "unsupported" && support.status !== "unavailable") return null;
  const headline =
    support.status === "unsupported"
      ? "GitHub stacks are not supported for this repository."
      : "GitHub stack data is unavailable right now.";
  return (
    <div
      role="status"
      className="flex items-start gap-2.5 rounded-lg border border-major/35 bg-major/[0.06] px-3 py-2.5 text-xs leading-5 text-txt-mid"
    >
      <AlertIcon />
      <div className="min-w-0">
        <p className="font-medium text-txt-hi">{headline}</p>
        {support.reason ? <p className="mt-0.5 text-txt-lo">{support.reason}</p> : null}
        {hasInferred ? (
          <p className="mt-0.5 text-txt-lo">
            Chains below are inferred from branch refs; they are not confirmed by GitHub.
          </p>
        ) : null}
      </div>
    </div>
  );
}
