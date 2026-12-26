import type { PullJobStep } from "./github-browser-api";

const MARK = { done: "bg-acc-green", running: "bg-acc-blue animate-pulse motion-reduce:animate-none", failed: "bg-crit", pending: "bg-ink-500" };

/** Steps of a local checkout, shown while a big pull request is prepared. */
export default function PullJobProgress({ steps, onCancel }: { steps: PullJobStep[]; onCancel: () => void }) {
  return (
    <section aria-label="Preparing local checkout" className="mt-3 rounded-lg border border-ink-700 bg-ink-900 px-4 py-3">
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-sm font-semibold text-txt-hi">Checking out locally</h3>
        <button type="button" onClick={onCancel} className="focus-ring min-h-9 rounded-md px-2 text-xs text-txt-lo hover:text-txt-hi">
          Cancel
        </button>
      </div>
      <p className="text-xs leading-5 text-txt-lo">This pull request is too large for GitHub to send as one diff.</p>
      <ol className="mt-2 flex flex-col gap-2">
        {steps.map((step) => (
          <li key={step.id} className="text-xs">
            <div className="flex items-center gap-2">
              <span aria-hidden="true" className={`size-2 shrink-0 rounded-full ${MARK[step.status]}`} />
              <span className={step.status === "pending" ? "text-txt-lo" : "text-txt-hi"}>{step.label}</span>
              <span className="min-w-0 flex-1 truncate text-right text-txt-lo">{step.detail}</span>
              <span className="sr-only">{step.status}</span>
            </div>
            {step.status === "running" ? (
              <div role="progressbar" aria-label={step.label} aria-valuenow={step.percent} aria-valuemin={0} aria-valuemax={100} className="ml-4 mt-1 h-1.5 overflow-hidden rounded-full bg-ink-700">
                <span
                  className={`block h-full rounded-full bg-acc-blue ${step.percent === undefined ? "w-1/3 animate-pulse motion-reduce:animate-none" : ""}`}
                  style={step.percent === undefined ? undefined : { width: `${step.percent}%` }}
                />
              </div>
            ) : null}
          </li>
        ))}
      </ol>
    </section>
  );
}
