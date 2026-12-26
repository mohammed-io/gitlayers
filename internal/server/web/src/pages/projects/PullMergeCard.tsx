import { useState, type ReactNode } from "react";
import { mergeStatus, type MergeStatus } from "../../lib/merge-status";
import type { PullAction, PullDetail } from "../../lib/pull-detail";
import { IconChevronDown } from "../../ui/icons";
import { relativeTime } from "./github-browser-model";
import { ConfirmButton } from "./PullControls";

type Run = (action: PullAction) => void;
type Method = PullDetail["mergeMethods"][number];

const DOT = { success: "bg-acc-green", failure: "bg-crit", pending: "bg-[#efbd6b]", neutral: "bg-txt-lo" };
const METHOD = { squash: "Squash and merge", merge: "Create a merge commit", rebase: "Rebase and merge" };
const EXPLAIN = {
  squash: (n: number) => `The ${n} commits from this branch will be combined into one commit in the base branch.`,
  merge: (n: number) => `All ${n} commits from this branch will be added to the base branch with a merge commit.`,
  rebase: (n: number) => `The ${n} commits from this branch will be rebased and added to the base branch.`,
};
const TONE: Record<MergeStatus["tone"], string> = {
  green: "bg-acc-green text-ink-950",
  gray: "bg-ink-500 text-txt-hi",
  red: "bg-crit text-ink-950",
  amber: "bg-[#efbd6b] text-ink-950",
  purple: "bg-purple-400 text-ink-950",
};
const PATHS: Record<MergeStatus["icon"], string> = {
  check: "M5 10.5l3.2 3L15 7",
  cross: "M6 6l8 8M14 6l-8 8",
  lock: "M6.5 9V7a3.5 3.5 0 017 0v2M5.5 9h9v6.5h-9z",
  clock: "M10 6v4.5l3 1.5",
  draft: "M6 5v10M14 5v2M14 10v1M14 14v1",
  merged: "M6 5v10M6 7c0 4 3 5 7 5M13 12h1",
  closed: "M6 6l8 8M14 6l-8 8",
};
const button = "focus-ring min-h-9 rounded-md border border-ink-600 bg-ink-800 px-3 text-sm font-semibold text-txt-hi hover:bg-ink-700 disabled:opacity-50";
// GitHub draws an empty track hatched, so "nothing yet" is not read as "none passed".
const HATCH = "repeating-linear-gradient(135deg, var(--color-ink-600, #3a3a41) 0 3px, transparent 3px 7px)";

function Badge({ icon, tone }: Pick<MergeStatus, "icon" | "tone">) {
  return (
    <span aria-hidden="true" className={`inline-flex size-9 shrink-0 items-center justify-center rounded-full ${TONE[tone]}`}>
      <svg width="20" height="20" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
        <path d={PATHS[icon]} />
      </svg>
    </span>
  );
}

/** GitHub-style split button. Merging takes a second, explicit click. */
function MergeButton({ pull, disabled, run }: { pull: PullDetail; disabled: boolean; run: Run }) {
  const [method, setMethod] = useState<Method>(pull.mergeMethods[0] ?? "squash");
  const [open, setOpen] = useState(false);
  const [armed, setArmed] = useState(false);
  const part = "focus-ring min-h-9 border border-ink-600 bg-ink-800 text-sm font-semibold text-txt-hi hover:bg-ink-700 disabled:opacity-50";

  if (armed) {
    return (
      <span className="flex flex-wrap items-center gap-2">
        <button type="button" autoFocus disabled={disabled} className={`${part} rounded-md px-4`} onClick={() => { setArmed(false); run({ action: "merge", method, expectedHeadSha: pull.headSha }); }}>
          Confirm: {METHOD[method].toLowerCase()} into {pull.baseRef}
        </button>
        <button type="button" className="focus-ring min-h-9 rounded-md px-2 text-xs text-txt-lo hover:text-txt-hi" onClick={() => setArmed(false)}>Cancel</button>
      </span>
    );
  }
  return (
    <span className="relative flex" onKeyDown={(e) => e.key === "Escape" && setOpen(false)}>
      <button type="button" disabled={disabled} className={`${part} rounded-l-md px-4`} onClick={() => setArmed(true)}>{METHOD[method]}</button>
      <button type="button" aria-label="Choose merge method" aria-haspopup="menu" aria-expanded={open} disabled={pull.mergeMethods.length < 2} className={`${part} -ml-px rounded-r-md px-2.5`} onClick={() => setOpen((v) => !v)}>
        <svg width="10" height="10" viewBox="0 0 10 10" fill="currentColor" aria-hidden="true"><path d="M1.5 3h7L5 7.5z" /></svg>
      </button>
      {open ? (
        <>
          <button type="button" tabIndex={-1} aria-hidden="true" className="fixed inset-0 z-10 cursor-default" onClick={() => setOpen(false)} />
          <span role="menu" className="absolute right-0 top-full z-20 mt-1.5 flex w-80 max-w-[80vw] flex-col gap-0.5 rounded-xl border border-ink-500 bg-ink-800 p-1.5 shadow-float">
            {pull.mergeMethods.map((m) => (
              <button key={m} type="button" role="menuitemradio" aria-checked={m === method} autoFocus={m === method} onClick={() => { setMethod(m); setOpen(false); }} className="focus-ring flex gap-2 rounded-lg px-2.5 py-2 text-left hover:bg-ink-700">
                <span aria-hidden="true" className="w-3.5 shrink-0 text-sm text-txt-hi">
                  {m === method ? <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8"><path d="M3 8.5l3.2 3L13 4.5" /></svg> : null}
                </span>
                <span className="min-w-0">
                  <span className="block text-sm font-semibold text-txt-hi">{METHOD[m]}</span>
                  <span className="mt-0.5 block text-xs font-normal leading-5 text-txt-lo">{EXPLAIN[m](pull.commits)}</span>
                </span>
              </button>
            ))}
          </span>
        </>
      ) : null}
    </span>
  );
}

function Head({ state, detail, children }: { state: MergeStatus; detail: ReactNode; children?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
      <div className="flex min-w-0 items-center gap-3">
        <Badge icon={state.icon} tone={state.tone} />
        <div className="min-w-0">
          <h3 className="text-sm font-semibold text-txt-hi">{state.title}</h3>
          <p className="mt-0.5 text-xs leading-5 text-txt-lo">{detail}</p>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">{children}</div>
    </div>
  );
}

/** Restore or delete the head branch, and revert, once the PR is no longer open. */
function Aftermath({ pull, run, pending }: { pull: PullDetail; run: Run; pending: boolean }) {
  if (!pull.canWrite) return null;
  return (
    <>
      {pull.state === "closed" ? <button type="button" disabled={pending} className={button} onClick={() => run({ action: "reopen" })}>Reopen</button> : null}
      {pull.headBranchExists === false ? <button type="button" disabled={pending} className={button} onClick={() => run({ action: "restore-branch" })}>Restore branch</button> : null}
      {pull.headBranchExists ? <ConfirmButton label="Delete branch" confirm="Yes, delete it" disabled={pending} onConfirm={() => run({ action: "delete-branch" })} className={button} /> : null}
      {pull.state === "merged" ? <ConfirmButton label="Revert" confirm="Open a revert pull request" disabled={pending} onConfirm={() => run({ action: "revert" })} className={button} /> : null}
    </>
  );
}

const CELLS = "flex flex-col divide-y divide-ink-700 border-t border-ink-700 sm:flex-row sm:divide-x sm:divide-y-0";

export default function PullMergeCard({
  url,
  pull,
  run,
  pending,
  onShowComments,
}: {
  url: string;
  pull: PullDetail;
  run: Run;
  pending: boolean;
  onShowComments: () => void;
}) {
  const [showChecks, setShowChecks] = useState(false);
  const state = mergeStatus(pull);
  const failing = pull.checks.filter((c) => c.state === "failure").length;
  const running = pull.checks.filter((c) => c.state === "pending").length;
  const passing = pull.checks.length - failing - running;
  const required = Math.max(0, (pull.requiredApprovals ?? 0) - pull.approvals);
  const bar = (parts: [number, string][]) => {
    const total = parts.reduce((sum, [n]) => sum + n, 0);
    return (
      <span aria-hidden="true" className="mt-2 flex h-1.5 overflow-hidden rounded-full" style={total ? undefined : { backgroundImage: HATCH }}>
        {total ? parts.map(([n, color], i) => (n ? <span key={i} className={color} style={{ width: `${(n / total) * 100}%` }} /> : null)) : null}
      </span>
    );
  };
  const title = (name: string, note: ReactNode, open?: boolean) => (
    <span className="flex items-center gap-1.5">
      <span className="text-xs font-semibold text-txt-hi">{name}</span>
      <span className="min-w-0 flex-1 truncate text-xs text-txt-lo">{note}</span>
      {open === undefined ? null : <IconChevronDown size={12} className={`shrink-0 text-txt-lo ${open ? "" : "-rotate-90"}`} />}
    </span>
  );
  const cell = "focus-ring block min-w-0 flex-1 px-4 py-3 text-left";

  if (pull.state !== "open") {
    return (
      <section aria-label="Merge status" className="rounded-lg border border-ink-700 bg-ink-900">
        <Head
          state={state}
          detail={
            pull.state === "merged" ? (
              <>
                <span className="font-semibold text-txt-mid">{pull.mergedBy?.login ?? "Someone"}</span> merged
                {pull.mergeCommitSha ? (
                  <> in <a href={pull.mergeCommitUrl || url} target="_blank" rel="noreferrer noopener" className="focus-ring rounded font-mono text-acc-blue hover:underline">{pull.mergeCommitSha.slice(0, 7)}</a></>
                ) : null}
                {pull.mergedAt ? ` ${relativeTime(pull.mergedAt)}` : ""}.
              </>
            ) : (
              state.detail
            )
          }
        >
          <Aftermath pull={pull} run={run} pending={pending} />
        </Head>
      </section>
    );
  }

  return (
    <section aria-label="Merge status" className="rounded-lg border border-ink-700 bg-ink-900">
      <Head state={state} detail={state.detail}>
        {state.icon === "cross" && state.title === "Merge conflicts" ? (
          <a href={`${url}/conflicts`} target="_blank" rel="noreferrer noopener" className={`${button} inline-flex items-center`}>Resolve conflicts</a>
        ) : null}
        {pull.canWrite ? <MergeButton pull={pull} disabled={pending || !state.canMerge} run={run} /> : null}
      </Head>

      <div className={CELLS}>
        <button type="button" aria-expanded={showChecks} disabled={!pull.checks.length} onClick={() => setShowChecks((v) => !v)} className={`${cell} enabled:hover:bg-ink-800`}>
          {title("Checks", <span className={failing ? "text-crit" : ""}>{failing ? `${failing} failing` : running ? `${running} running` : ""}</span>, pull.checks.length ? showChecks : undefined)}
          {bar([[failing, "bg-crit"], [running, "bg-[#efbd6b]"], [passing, "bg-acc-green"]])}
        </button>
        <button type="button" onClick={onShowComments} className={`${cell} hover:bg-ink-800`}>
          {title("Comments", pull.comments || "", false)}
          {bar([[pull.comments, "bg-acc-green"]])}
        </button>
        <div className={cell}>
          {title("Approvals", required ? `${required} still required` : pull.approvals || "")}
          {bar([[pull.approvals, "bg-acc-green"], [required, "bg-ink-500"]])}
        </div>
      </div>

      {showChecks && pull.checks.length ? (
        <ul className="max-h-56 divide-y divide-ink-700 overflow-y-auto border-t border-ink-700">
          {pull.checks.map((check, i) => (
            <li key={`${check.name}-${i}`} className="flex items-center gap-2 px-4 py-2 text-xs">
              <span aria-hidden="true" className={`size-2 shrink-0 rounded-full ${DOT[check.state]}`} />
              <span className="sr-only">{check.state}</span>
              {check.url ? (
                <a href={check.url} target="_blank" rel="noreferrer noopener" className="focus-ring min-w-0 truncate rounded text-txt-hi hover:underline">{check.name}</a>
              ) : (
                <span className="min-w-0 truncate text-txt-hi">{check.name}</span>
              )}
              <span className="shrink-0 text-txt-lo">{check.detail}</span>
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  );
}

/** Same shape as the card, so nothing jumps when GitHub answers. */
export function PullMergeLoading({ error, retry }: { error?: string; retry: () => void }) {
  const pulse = "block animate-pulse rounded bg-ink-700 motion-reduce:animate-none";
  return (
    <section aria-label="Merge status" aria-busy={!error} className="rounded-lg border border-ink-700 bg-ink-900">
      <div className="flex min-h-[61px] flex-wrap items-center justify-between gap-3 px-4 py-3">
        {error ? (
          <p role="alert" className="min-w-0 text-xs leading-5 text-crit">
            {error}{" "}
            <button type="button" className="focus-ring underline" onClick={retry}>Try again</button>
          </p>
        ) : (
          <>
            <span role="status" className="flex items-center gap-3">
              <span className="sr-only">Loading merge status</span>
              <span className={`${pulse} size-9 rounded-full`} />
              <span className="flex flex-col gap-2">
                <span className={`${pulse} h-3.5 w-40`} />
                <span className={`${pulse} h-3 w-56`} />
              </span>
            </span>
            <span className={`${pulse} h-9 w-40`} />
          </>
        )}
      </div>
      <div className={CELLS}>
        {["Checks", "Comments", "Approvals"].map((name) => (
          <div key={name} className="min-w-0 flex-1 px-4 py-3">
            <span className="text-xs font-semibold text-txt-hi">{name}</span>
            <span className={`mt-2 h-1.5 w-full ${error ? "block rounded-full bg-ink-700" : pulse}`} />
          </div>
        ))}
      </div>
    </section>
  );
}
