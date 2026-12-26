import { useState } from "react";
import { IconX } from "../../ui/icons";
import type { PullSummary } from "./github-browser-api";

const DOT: Record<string, string> = { success: "bg-acc-green", failure: "bg-crit", pending: "bg-[#efbd6b]", neutral: "bg-txt-lo" };

function ChecksDialog({ checks, onClose }: { checks: NonNullable<PullSummary["checks"]>; onClose: () => void }) {
  return (
    <dialog
      ref={(node) => {
        if (node && !node.open) node.showModal();
      }}
      aria-label="Checks"
      onClose={onClose}
      onClick={(e) => e.target === e.currentTarget && onClose()}
      className="m-auto w-[min(560px,100vw-24px)] overflow-hidden rounded-xl border border-ink-500 bg-ink-800 p-0 text-txt-hi shadow-float backdrop:bg-black/60"
    >
      <header className="flex items-start justify-between gap-3 border-b border-ink-700 px-4 py-3">
        <div>
          <h2 className={`text-sm font-semibold ${checks.failed ? "text-crit" : ""}`}>
            {checks.failed ? "Some checks were not successful" : checks.pending ? "Checks are still running" : "All checks passed"}
          </h2>
          <p className="mt-0.5 text-xs text-txt-lo">
            {checks.passed} successful, {checks.failed} failing, {checks.pending} pending
          </p>
        </div>
        <button type="button" aria-label="Close" onClick={onClose} className="focus-ring inline-flex size-9 items-center justify-center rounded-md text-txt-lo hover:bg-ink-700 hover:text-txt-hi">
          <IconX size={14} />
        </button>
      </header>
      <ul className="max-h-[50vh] divide-y divide-ink-700 overflow-y-auto">
        {checks.items.map((check, i) => (
          <li key={`${check.name}-${i}`} className="flex items-center gap-2 px-4 py-2.5 text-xs">
            <span aria-hidden="true" className={`size-2 shrink-0 rounded-full ${DOT[check.state] ?? DOT.neutral}`} />
            <span className="sr-only">{check.state}</span>
            <span className="min-w-0 truncate font-semibold">{check.name}</span>
            <span className="min-w-0 flex-1 truncate text-txt-lo">{check.detail}</span>
            {check.url ? (
              <a href={check.url} target="_blank" rel="noreferrer noopener" className="focus-ring rounded text-acc-blue hover:underline">Details</a>
            ) : null}
          </li>
        ))}
      </ul>
    </dialog>
  );
}

/** Line counts, checks, tasks, stack place and comments for one list row. */
export default function PullRowStats({ pr }: { pr: PullSummary }) {
  const [open, setOpen] = useState(false);
  const checks = pr.checks;
  const hasLines = pr.additions !== undefined && pr.deletions !== undefined;
  return (
    <>
      {hasLines ? (
        <span className="font-mono tabular-nums">
          <span className="text-acc-green">+{pr.additions}</span> <span className="text-crit">−{pr.deletions}</span>
        </span>
      ) : null}
      {checks?.total ? (
        <button type="button" onClick={() => setOpen(true)} className="focus-ring pointer-events-auto relative inline-flex min-h-6 items-center gap-1 rounded px-1 hover:bg-ink-700 hover:text-txt-hi">
          <span aria-hidden="true" className={`size-2 rounded-full ${checks.failed ? DOT.failure : checks.pending ? DOT.pending : DOT.success}`} />
          <span className="underline decoration-dotted underline-offset-2">{checks.passed}/{checks.total} checks</span>
        </button>
      ) : null}
      {pr.tasksTotal ? <span>{pr.tasksDone} of {pr.tasksTotal} tasks</span> : null}
      {pr.stackSize ? <span>Stack {pr.stackPosition}/{pr.stackSize}</span> : null}
      {pr.comments ? <span>{pr.comments} comments</span> : null}
      {open && checks ? <ChecksDialog checks={checks} onClose={() => setOpen(false)} /> : null}
    </>
  );
}
