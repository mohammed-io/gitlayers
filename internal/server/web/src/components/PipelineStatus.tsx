import { useState, type ReactNode } from "react";
import { formatDuration, passElapsed, retryPipeline, usePassLog, usePipeline, usePipelineStreamLive } from "../lib/pipeline";
import { navigate } from "../router";
import { isGenerating, pendingPass } from "../lib/pending-pass";
import { routeToHash, type PipelinePass } from "../types";
import { Chip, Dot } from "../ui/kit";
import { IconCheckCircle, IconRefresh, IconSpinner, IconX } from "../ui/icons";

const STATUS_DOT: Record<string, string> = {
  idle: "#6b6b74",
  pending: "#6b6b74",
  running: "#60a5fa",
  done: "#3fb970",
  failed: "#f16a5f",
};

export function RetryButton({
  projectID,
  pass,
  label,
  disabledReason,
  primary,
}: {
  projectID: string;
  primary?: boolean;
  pass?: string;
  label: string;
  /** When set, the button is disabled with this tooltip: a sibling pass is
   * still running, and the pipeline serializes retries behind live work. */
  disabledReason?: string;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const entry = usePipeline();
  // A failed step with saved batches can run only the ones still missing.
  const target = entry.status === "ready" ? entry.snapshot.passes.find((p) => p.name === pass) : undefined;
  const canContinue = target?.status === "failed" && (target.batchesDone ?? 0) > 0;
  const start = (mode?: "continue" | "retry") => {
    setBusy(true);
    setError(null);
    retryPipeline(projectID, pass, mode)
      .catch((e: Error) => setError(e.message))
      .finally(() => setBusy(false));
  };
  return (
    <span className="inline-flex items-center gap-1.5">
      {canContinue ? (
        <button
          type="button"
          disabled={busy || !!disabledReason}
          title={disabledReason ?? `Run only the batches still missing (${target.batchesDone} of ${target.batchesTotal} saved)`}
          onClick={() => start("continue")}
          className="focus-ring inline-flex items-center gap-1 rounded-md border border-[#62dfaa]/60 px-2 py-1 text-2xs font-semibold text-[#62dfaa] hover:bg-ink-700 disabled:opacity-50"
        >
          Continue
        </button>
      ) : null}
      <button
        type="button"
        disabled={busy || !!disabledReason}
        title={disabledReason}
        onClick={() => start(canContinue ? "retry" : undefined)}
        className={primary
          ? "focus-ring inline-flex min-h-9 w-full items-center justify-center gap-1.5 rounded-md bg-[#efbd6b] px-3 text-xs font-semibold text-[#2a1d05] hover:bg-[#ffce80] disabled:opacity-60"
          : "inline-flex items-center gap-1 rounded-md border border-ink-500 px-2 py-1 text-2xs text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi disabled:opacity-50"}
      >
        {busy ? <IconSpinner size={12} /> : <IconRefresh size={12} />}
        {busy ? "Starting…" : label}
      </button>
      {error ? <span className="text-2xs text-crit">{error}</span> : null}
    </span>
  );
}

/** A retry is only accepted once no pass is running (the server answers
 * 409 otherwise): name the blocker so the button doesn't look broken. */
function runningBlocker(passes: PipelinePass[]): string | undefined {
  const running = passes.find((p) => p.status === "running");
  return running
    ? `Waiting for ${running.title.toLowerCase()} to finish — retry lands then`
    : undefined;
}

/**
 * Inline generating/failed banner for one pipeline pass. Rendered by the page
 * that consumes the pass's artifact when that artifact is absent.
 */
export function PipelineBanner({ passName, what, hasOwnAction = false }: { passName: PipelinePass["name"]; what: string; hasOwnAction?: boolean }) {
  const entry = usePipeline();
  if (entry.status !== "ready") return null;
  const pass = entry.snapshot.passes.find((p) => p.name === passName);
  if (!pass) return null;
  const { projectID } = entry;

  // Stale: the pass completed, but against a diff that has since changed.
  // The artifact is still served — labeled honestly as a previous run.
  if (pass.status === "done") {
    if (!entry.snapshot.stale) return null;
    return (
      <div className="flex flex-wrap items-center gap-2 rounded-lg border border-acc-orange/40 bg-acc-orange/5 px-3 py-2.5">
        <IconRefresh size={14} className="shrink-0 text-acc-orange" />
        <p className="min-w-0 flex-1 text-xs text-txt-mid">
          <span className="font-medium text-txt-hi">{pass.title} is from a previous run.</span>{" "}
          The diff changed since it was generated, so {what.toLowerCase()} may be out of date.
        </p>
        <RetryButton projectID={projectID} pass={pass.name} label={`Regenerate ${pass.title.toLowerCase()}`} />
      </div>
    );
  }

  if (pass.status === "failed") {
    return (
      <div className="flex flex-wrap items-center gap-2 rounded-lg border border-crit/40 bg-crit/5 px-3 py-2.5">
        <IconX size={14} className="shrink-0 text-crit" />
        <p className="min-w-0 flex-1 text-xs text-txt-mid">
          <span className="font-medium text-txt-hi">{pass.title} failed.</span>{" "}
          {what} unavailable.
          {pass.error ? <span className="mt-0.5 block font-mono text-[10px] text-txt-faint">{pass.error}</span> : null}
        </p>
        <RetryButton
          projectID={projectID}
          pass={pass.name}
          label={`Retry ${pass.title.toLowerCase()}`}
        />
      </div>
    );
  }

  if (pass.status === "running") {
    return (
      <div className="flex flex-wrap items-center gap-2 rounded-lg border border-ink-600 bg-ink-850 px-3 py-2.5">
        <IconSpinner size={14} className="shrink-0 text-acc-blue" />
        <p className="min-w-0 flex-1 text-xs text-txt-mid">
          <span className="font-medium text-txt-hi">{pass.title} is being generated…</span>{" "}
          {what} will appear here when it lands.
          <span className="mt-0.5 block font-mono text-[10px] text-txt-faint">
            {pass.harness} · {pass.model} · {formatDuration(passElapsed(pass))}
            {pass.attempt > 1 ? ` · attempt ${pass.attempt}` : ""}
          </span>
        </p>
      </div>
    );
  }

  // pending — no timer: it has not started. "Generate now" resumes the
  // whole tail, which still needs every pass idle; per-pass retries have no
  // such gate.
  const pending = pendingPass(entry.snapshot.overall, hasOwnAction);
  if (pending === "hidden") return null;
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-lg border border-ink-600 bg-ink-850 px-3 py-2.5">
      {pending === "queued" ? <IconSpinner size={14} className="shrink-0 text-acc-blue" /> : <Dot color={STATUS_DOT.pending} />}
      <p className="min-w-0 flex-1 text-xs text-txt-mid">
        <span className="font-medium text-txt-hi">{pass.title} {pending === "queued" ? "is queued." : "has not run."}</span>{" "}
        {pending === "queued" ? `It generates after the earlier passes land; ${what} appears here then.` : `${what} appears here once it does.`}
      </p>
      <RetryButton
        projectID={projectID}
        label="Generate now"
        disabledReason={runningBlocker(entry.snapshot.passes)}
      />
    </div>
  );
}

/**
 * Extracts a pass's input coverage from its log (QALAMIO-62): the host logs
 * "<pass> coverage: N files with content, M elided" when the prompt is
 * rendered. Surfaced wherever zero-findings states render, so an empty
 * result never reads as a clean bill of health when the context budget
 * elided most of the diff.
 */
function passCoverage(log: string | undefined): string | null {
  const m = log?.match(/(\w+) coverage: (\d+) files? with content, (\d+) elided/);
  return m ? `${m[2]} ${m[2] === "1" ? "file" : "files"} with content, ${m[3]} elided in the prompt context` : null;
}

/**
 * Inline hint for a pass that completed but produced nothing for this view
 * (the model returned empty output — the pass never failed, so the regular
 * banner stays hidden). Offers a lone-pass regenerate against the same
 * snapshot. Hidden while the pass runs/fails — the banner covers those.
 */
export function EmptyPassHint({ passName, what, label }: { passName: PipelinePass["name"]; what: string; label: string }) {
  const entry = usePipeline();
  const passLog = usePassLog(entry.status === "ready" ? entry.projectID : "", passName, false, entry.status === "ready");
  if (entry.status !== "ready") return null;
  const pass = entry.snapshot.passes.find((p) => p.name === passName);
  if (!pass || pass.status !== "done" || entry.snapshot.stale) return null;
  const coverage = passCoverage(passLog?.log);
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-lg border border-ink-600 bg-ink-850/60 px-3 py-2.5">
      <IconRefresh size={14} className="shrink-0 text-txt-lo" />
      <p className="min-w-0 flex-1 text-xs text-txt-mid">
        <span className="font-medium text-txt-hi">No {what} were generated.</span>{" "}
        The {pass.title.toLowerCase()} pass finished without any — regenerate it against the same diff.
        {coverage ? (
          <span className="mt-0.5 block font-mono text-[10px] text-txt-faint">Coverage: {coverage}.</span>
        ) : null}
      </p>
      <RetryButton projectID={entry.projectID} pass={pass.name} label={label} />
    </div>
  );
}

/**
 * Inline notice for pages that are already showing a pass's data from the
 * previous run while that pass regenerates. Disappears once the pass lands.
 */
export function PreviousRunNotice({ passName, what }: { passName: PipelinePass["name"]; what: string }) {
  const entry = usePipeline();
  if (entry.status !== "ready") return null;
  const pass = entry.snapshot.passes.find((p) => p.name === passName);
  const live = pass?.status === "running" || (pass?.status === "pending" && isGenerating(entry.snapshot.overall));
  if (!pass || !live) return null;
  return (
    <div className="mb-3 flex items-center gap-2 rounded-lg border border-ink-600 bg-ink-850 px-3 py-2 text-xs text-txt-mid">
      <IconSpinner size={13} className="shrink-0 text-acc-blue" />
      <span>
        <b className="font-medium text-txt-hi">{pass.title} is regenerating</b> — this view shows
        data from the previous run until the new {what} land.
      </span>
      <span className="ml-auto font-mono text-2xs text-txt-faint">
        {pass.harness} · {formatDuration(passElapsed(pass))}
      </span>
    </div>
  );
}

/** Sidebar card: overall pipeline state with per-pass timings. Pass titles
 * link to the pipeline page (agent output per pass). */
export function PipelineCard() {
  const entry = usePipeline();
  // Hooks before any early return: the card mounts/unmounts whole, but a
  // loading→ready flip must not reorder hook calls.
  const liveProject = entry.status === "ready" ? entry.projectID : null;
  const live = usePipelineStreamLive(liveProject);
  if (entry.status !== "ready") return null;
  const { snapshot, projectID } = entry;
  const idle = snapshot.overall === "idle";
  const regenerating = snapshot.overall === "running" || snapshot.overall === "pending";
  return (
    <div className="rounded-lg border border-ink-700 bg-ink-900 px-2.5 py-2 mb-2">
      <div className="flex items-center gap-1.5">
        <span className="flex size-3 shrink-0 items-center justify-center">
          <Dot color={STATUS_DOT[snapshot.overall] ?? STATUS_DOT.pending} />
        </span>
        <span className="text-[13px] text-txt-hi">Generation</span>
        {live ? (
          <span
            className="rounded border border-acc-blue/40 px-1 py-px font-mono text-[9px] uppercase tracking-wide text-acc-blue"
            title="Updates arrive over the live pipeline stream; the 2s poll is paused"
          >
            live
          </span>
        ) : null}
        <span className="ml-auto font-mono text-2xs capitalize tabular-nums text-txt-faint">
          {idle ? "Not started" : snapshot.overall}
          {idle ? null : ` · ${formatDuration(snapshot.passes.reduce((total, p) => total + passElapsed(p), 0))}`}
        </span>
      </div>
      {regenerating ? (
        <p className="mt-1 text-2xs leading-4 text-txt-faint">
          Regenerating — data below is from the previous run until each pass lands.
        </p>
      ) : null}
      <div className="mt-1.5 flex flex-col gap-1">
        {snapshot.passes.map((p) => (
          <div key={p.name} className="flex items-center gap-1.5 text-2xs">
            {p.status === "running" || (p.status === "pending" && regenerating) ? (
              <IconSpinner size={12} className="shrink-0 text-acc-blue" />
            ) : p.status === "done" ? (
              <IconCheckCircle size={12} className="shrink-0 text-acc-green" />
            ) : p.status === "failed" ? (
              <IconX size={12} className="shrink-0 text-crit" />
            ) : (
              <span className="flex size-3 shrink-0 items-center justify-center">
                <Dot color={STATUS_DOT[p.status] ?? STATUS_DOT.pending} />
              </span>
            )}
            <button
              type="button"
              className="min-w-0 flex-1 truncate text-left text-txt-mid transition-colors hover:text-txt-hi focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
              title={`Open ${p.title} output`}
              onClick={() => navigate(routeToHash({ name: "pipeline", pass: p.name, projectID }))}
            >
              {p.title}
            </button>
            <span className="shrink-0 font-mono text-txt-faint">
              {p.status === "done" || p.status === "failed" || p.status === "running"
                ? formatDuration(passElapsed(p))
                : "—"}
            </span>
            {p.status === "failed" ? (
              <RetryButton projectID={projectID} pass={p.name} label="Retry" />
            ) : null}
          </div>
        ))}
      </div>
      {idle ? (
        <div className="mt-1.5">
          <RetryButton projectID={projectID} label="Generate" />
        </div>
      ) : null}
      {snapshot.overall === "done" && !snapshot.stale ? (
        <div className="mt-1.5">
          <RetryButton projectID={projectID} pass="layers" label="Regenerate" />
        </div>
      ) : null}
      {snapshot.stale && snapshot.overall === "done" ? (
        <div className="mt-1.5 flex items-center gap-1.5">
          <span className="text-2xs text-acc-orange">Diff changed since this run.</span>
          <RetryButton projectID={projectID} pass="layers" label="Regenerate" />
        </div>
      ) : null}
    </div>
  );
}

/** Small mark beside a nav item: spinning while generating, then its outcome. */
export function GenerationMark({ pass }: { pass?: "layers" }) {
  const entry = usePipeline();
  const snapshot = entry.status === "ready" ? entry.snapshot : null;
  // With `pass`, only that step decides the mark; without it, the whole run.
  const status = (pass ? snapshot?.passes.find((p) => p.name === pass)?.status : snapshot?.overall) ?? "idle";
  // A step is listed as "pending" before anything has started, so pending only
  // counts as active while the run itself is going.
  const overall = snapshot?.overall ?? "idle";
  const running = overall === "running" || overall === "pending";
  const active = status === "running" || (status === "pending" && running);
  const stale = !!snapshot?.stale && !active && status !== "idle" && status !== "pending";
  const label = stale ? "out of date" : status === "idle" || (status === "pending" && !active) ? "not run" : status;
  return (
    <span role="status" aria-label={`${pass ? "Layering" : "Generation"} ${label}`} title={`${pass ? "Layering" : "Generation"} ${label}`} className="flex size-3 shrink-0 items-center justify-center">
      {active ? (
        <IconSpinner size={12} className="text-acc-blue" />
      ) : stale ? (
        <span className="size-2 rounded-full bg-[#efbd6b]" />
      ) : status === "failed" ? (
        <IconX size={12} className="text-crit" />
      ) : status === "done" ? (
        <IconCheckCircle size={12} className="text-acc-green" />
      ) : (
        <span className="size-2 rounded-full bg-ink-500" />
      )}
    </span>
  );
}

/** Shows the per-pass card while its child is hovered or focused. */
export function GenerationHover({ children, narrow = false }: { children: ReactNode; narrow?: boolean }) {
  return (
    <div className={`group/gen relative ${narrow ? "flex items-stretch" : "flex flex-col"}`}>
      {children}
      <div className={`invisible absolute left-0 top-full z-40 pt-1 opacity-0 transition-opacity delay-150 group-focus-within/gen:visible group-focus-within/gen:opacity-100 group-hover/gen:visible group-hover/gen:opacity-100 ${narrow ? "w-60" : "right-0"}`}>
        <div className="shadow-float empty:hidden [&>div]:mb-0">
          <PipelineCard />
        </div>
      </div>
    </div>
  );
}

/** Above the layer list: what is being generated, or that it is out of date. */
export function LayerListStatus() {
  const entry = usePipeline();
  if (entry.status !== "ready") return null;
  const { snapshot, projectID } = entry;
  if (isGenerating(snapshot.overall)) {
    const running = snapshot.passes.filter((p) => p.status === "running");
    const done = snapshot.passes.filter((p) => p.status === "done").length;
    const layering = running.some((p) => p.name === "layers");
    return (
      <div role="status" className="mb-1 rounded-lg border border-ink-700 bg-ink-850 px-2.5 py-2 text-xs">
        <p className="flex items-center gap-2 text-txt-hi">
          <IconSpinner size={12} className="shrink-0 text-acc-blue" />
          <span className="min-w-0 flex-1 truncate">
            {layering ? "Grouping changes into layers…" : `${running.map((p) => p.title).join(", ") || "Starting"}…`}
          </span>
          <span className="shrink-0 font-mono tabular-nums text-txt-lo">
            {formatDuration(Math.max(0, ...running.map(passElapsed)))}
          </span>
        </p>
        <div role="progressbar" aria-label="Generation steps" aria-valuenow={done} aria-valuemin={0} aria-valuemax={snapshot.passes.length} className="mt-1.5 flex gap-1">
          {snapshot.passes.map((p) => (
            <span key={p.name} title={p.title} className={`h-1 flex-1 rounded-full ${p.status === "done" ? "bg-acc-green" : p.status === "failed" ? "bg-crit" : p.status === "running" ? "animate-pulse bg-acc-blue motion-reduce:animate-none" : "bg-ink-600"}`} />
          ))}
        </div>
      </div>
    );
  }
  // Never rerun by itself: regenerating costs a model run, so the reader decides.
  if (snapshot.stale && snapshot.overall !== "idle") {
    return (
      <div className="mb-1 flex flex-col gap-1.5 rounded-lg border border-[#57432a] bg-[#251f18] px-2.5 py-2">
        <p className="text-xs leading-4 text-[#ebd7bb]">The code changed since this review was generated.</p>
        <RetryButton projectID={projectID} pass="layers" label="Regenerate review" primary />
      </div>
    );
  }
  return null;
}
