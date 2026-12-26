import { useId, useMemo, useState, type FormEvent } from "react";
import type { Feedback } from "../../types";
import {
  DEFAULT_PUBLISH_TRANSPORT,
  GitHubPublishApiError,
  PUBLISH_ATTRIBUTION,
  buildPublishRequest,
  canRetryPublish,
  coordinateErrorLine,
  prTargetError,
  publishErrorHint,
  publishResultSummary,
  publishStatusLabel,
  requestPublishGitHubComments,
  resultStatusLabel,
  retryableCount,
  selectPublishCommentIds,
  skipReasonLabel,
  transportLabel,
  type GitHubPublishRequest,
  type GitHubPublishResponse,
  type PublishTransport,
} from "../../lib/github-publish";
import { rangeLabel } from "../../lib/feedback-evidence";
import { Chip } from "../../ui/kit";
import { IconSpinner } from "../../ui/icons";

function safeGitHubUrl(url?: string): string | null {
  if (!url) return null;
  try {
    const parsed = new URL(url);
    if (parsed.protocol !== "https:") return null;
    if (!/(^|\.)github\.com$/i.test(parsed.hostname)) return null;
    return parsed.toString();
  } catch {
    return null;
  }
}

function resultTone(status: string): "green" | "blue" | "neutral" | "red" | "orange" {
  switch (status) {
    case "posted":
      return "green";
    case "already_posted":
      return "blue";
    case "failed":
      return "red";
    case "in_progress":
      return "orange";
    default:
      return "neutral";
  }
}

function resultLocation(
  result: GitHubPublishResponse["results"][number],
  feedback: Feedback | undefined,
): string {
  const file = result.filePath ?? feedback?.filePath;
  const start = result.startLine ?? feedback?.startLine;
  const line = result.line ?? feedback?.endLine ?? feedback?.startLine;
  if (!file) return result.commentId;
  const range =
    start && line && start !== line
      ? `${start}–${line}`
      : line
        ? `${line}`
        : "";
  const side = result.side ? ` · ${result.side}` : "";
  return `${file}${range ? `:${range}` : ""}${side}`;
}

interface PendingPublish {
  request: GitHubPublishRequest;
  commentCount: number;
}

/**
 * Explicit human-triggered GitHub PR comment publishing (GITHUB-API.md).
 * Selecting a transport and confirming is required every time; nothing is
 * posted on mount, on local submit, or in the background. All network calls
 * go through requestPublishGitHubComments so tests can inject a mock fetch.
 */
export default function GitHubPublishPanel({
  projectID,
  sessionID,
  feedback,
  stale = false,
  initialPR = "",
}: {
  projectID: string;
  sessionID: string;
  feedback: Feedback[];
  stale?: boolean;
  initialPR?: string;
}) {
  const [pr, setPr] = useState(initialPR);
  const [transport, setTransport] = useState<PublishTransport>(
    DEFAULT_PUBLISH_TRANSPORT,
  );
  const [excluded, setExcluded] = useState<Set<string>>(new Set());
  const [pending, setPending] = useState<PendingPublish | null>(null);
  const [lastRequest, setLastRequest] = useState<GitHubPublishRequest | null>(
    null,
  );
  const [busy, setBusy] = useState(false);
  const [prError, setPrError] = useState<string | null>(null);
  const [selectionError, setSelectionError] = useState<string | null>(null);
  const [error, setError] = useState<Error | null>(null);
  const [result, setResult] = useState<GitHubPublishResponse | null>(null);

  const headingId = useId();
  const prInputId = useId();
  const prHintId = useId();
  const prErrorId = useId();
  const transportName = useId();
  const chooserId = useId();

  const unresolved = useMemo(
    () => feedback.filter((item) => !item.resolved),
    [feedback],
  );
  const selected = useMemo(
    () => unresolved.filter((item) => !excluded.has(item.id)),
    [unresolved, excluded],
  );
  const feedbackById = useMemo(
    () => new Map(feedback.map((item) => [item.id, item])),
    [feedback],
  );
  const allSelected = unresolved.length > 0 && selected.length === unresolved.length;

  const toggle = (id: string) => {
    setSelectionError(null);
    setExcluded((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };
  const selectAll = () => {
    setSelectionError(null);
    setExcluded(new Set());
  };
  const clearAll = () => {
    setExcluded(new Set(unresolved.map((item) => item.id)));
  };

  const reviewPublish = (event?: FormEvent) => {
    event?.preventDefault();
    if (busy || pending) return;
    setError(null);
    setResult(null);
    const targetError = prTargetError(pr);
    setPrError(targetError);
    if (targetError) return;
    const selection = selectPublishCommentIds(
      unresolved.map((item) => item.id),
      selected.map((item) => item.id),
    );
    if (!selection.ok) {
      setSelectionError("Select at least one unresolved comment to publish.");
      return;
    }
    setSelectionError(null);
    setPending({
      request: buildPublishRequest({
        pr,
        transport,
        commentIds: selection.commentIds,
      }),
      commentCount: selected.length,
    });
  };

  const runPublish = async (request: GitHubPublishRequest) => {
    if (busy) return;
    setBusy(true);
    setError(null);
    setResult(null);
    setLastRequest(request);
    try {
      const response = await requestPublishGitHubComments(
        projectID,
        sessionID,
        request,
      );
      setResult(response);
      setPending(null);
      setSelectionError(null);
    } catch (err) {
      setPending(null);
      setError(
        err instanceof GitHubPublishApiError
          ? err
          : new Error(
              "Couldn't reach the letsreview server. Check that it is still running and retry.",
            ),
      );
    } finally {
      setBusy(false);
    }
  };

  const confirmPublish = () => {
    if (!pending || busy) return;
    void runPublish(pending.request);
  };

  const shownError = error instanceof GitHubPublishApiError ? error : null;
  const errorHint = shownError ? publishErrorHint(shownError) : "";

  return (
    <section
      aria-labelledby={headingId}
      className="mt-4 rounded-lg border border-ink-700 bg-[#131316] p-3 sm:p-4"
    >
      <h2 id={headingId} className="text-base font-semibold text-txt-hi">
        Publish to GitHub
      </h2>
      <p className="mt-0.5 text-xs leading-relaxed text-txt-lo">
        Post selected unresolved comments as inline review comments on a
        GitHub pull request. Nothing is posted until you confirm.
      </p>
      {stale ? (
        <p
          role="note"
          className="mt-2 rounded-md border border-major/40 bg-major/10 px-2.5 py-1.5 text-xs leading-relaxed text-major"
        >
          This review is stale — the diff changed since it was captured.
          Preflight verifies comments against the pull request before posting.
        </p>
      ) : null}

      <form className="mt-3 space-y-3" onSubmit={reviewPublish} aria-busy={busy}>
        <div>
          <label
            htmlFor={prInputId}
            className="text-sm font-medium text-txt-hi"
          >
            Pull request
          </label>
          <p id={prHintId} className="text-xs text-txt-lo">
            Enter a PR number or paste its GitHub URL.
          </p>
          <input
            id={prInputId}
            type="text"
            value={pr}
            onChange={(event) => {
              setPr(event.target.value);
              if (prError) setPrError(null);
            }}
            disabled={busy || pending !== null}
            autoComplete="off"
            spellCheck={false}
            aria-invalid={prError ? true : undefined}
            aria-describedby={`${prHintId}${prError ? ` ${prErrorId}` : ""}`}
            placeholder="123 or https://github.com/owner/repo/pull/123"
            className="focus-ring mt-1.5 block min-h-11 w-full rounded-md border border-ink-500 bg-ink-900 px-3 text-base text-txt-hi placeholder:text-txt-lo disabled:opacity-60 sm:text-sm"
          />
          {prError ? (
            <p id={prErrorId} role="alert" className="mt-1 text-xs text-crit">
              {prError}
            </p>
          ) : null}
        </div>

        <fieldset disabled={busy || pending !== null}>
          <legend className="text-sm font-medium text-txt-hi">Connection</legend>
          <div className="mt-1.5 flex flex-col gap-2 sm:flex-row">
            {(
              [
                {
                  value: "gh" as const,
                  description: "Uses your existing gh CLI authentication.",
                },
                {
                  value: "api" as const,
                  description:
                    "Uses GITHUB_TOKEN or GH_TOKEN from the letsreview server.",
                },
              ]
            ).map((option) => {
              const checked = transport === option.value;
              return (
                <label
                  key={option.value}
                  className={`flex min-h-11 flex-1 cursor-pointer items-start gap-2 rounded-md border px-3 py-2 transition-colors ${
                    checked
                      ? "border-acc-blue/60 bg-acc-blue/10"
                      : "border-ink-600 bg-ink-900 hover:bg-ink-800"
                  }`}
                >
                  <input
                    type="radio"
                    name={transportName}
                    value={option.value}
                    checked={checked}
                    onChange={() => setTransport(option.value)}
                    disabled={busy || pending !== null}
                    className="mt-0.5 h-4 w-4 shrink-0 accent-acc-blue"
                  />
                  <span className="min-w-0">
                    <span className="flex flex-wrap items-center gap-1.5 text-sm font-medium text-txt-hi">
                      {transportLabel(option.value)}
                      {option.value === "gh" ? (
                        <span className="rounded border border-ink-500 px-1.5 py-px text-2xs font-normal text-txt-lo">
                          Default
                        </span>
                      ) : null}
                    </span>
                    <span className="mt-0.5 block text-xs leading-relaxed text-txt-lo">
                      {option.description}
                    </span>
                  </span>
                </label>
              );
            })}
          </div>
        </fieldset>

        <div>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="text-sm font-medium text-txt-hi">
              Comments to publish
            </div>
            {unresolved.length > 0 ? (
              <span className="text-xs tabular-nums text-txt-mid">
                {selected.length} of {unresolved.length} selected
              </span>
            ) : null}
          </div>
          {unresolved.length === 0 ? (
            <p className="mt-1 text-sm text-txt-lo">
              No unresolved comments to publish.
            </p>
          ) : (
            <>
              <div className="mt-1.5 flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={selectAll}
                  disabled={busy || pending !== null || allSelected}
                  className="focus-ring min-h-11 rounded-md border border-ink-500 px-2.5 text-xs text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi disabled:opacity-40 sm:min-h-8"
                >
                  Select all
                </button>
                <button
                  type="button"
                  onClick={clearAll}
                  disabled={busy || pending !== null || selected.length === 0}
                  className="focus-ring min-h-11 rounded-md border border-ink-500 px-2.5 text-xs text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi disabled:opacity-40 sm:min-h-8"
                >
                  Clear
                </button>
              </div>
              <details
                id={chooserId}
                className="mt-1.5 rounded-md border border-ink-600 bg-ink-900"
              >
                <summary className="focus-ring flex min-h-11 cursor-pointer items-center px-3 text-xs font-medium text-txt-mid">
                  Choose individual comments
                </summary>
                <ul className="max-h-72 divide-y divide-ink-700 overflow-y-auto border-t border-ink-700">
                  {unresolved.map((item) => (
                    <li key={item.id}>
                      <label className="flex min-h-11 cursor-pointer items-start gap-2 px-3 py-2">
                        <input
                          type="checkbox"
                          checked={!excluded.has(item.id)}
                          onChange={() => toggle(item.id)}
                          disabled={busy || pending !== null}
                          className="mt-0.5 h-4 w-4 shrink-0 accent-acc-blue"
                        />
                        <span className="min-w-0 flex-1">
                          <span className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
                            <span className="break-all font-mono text-xs text-acc-blue">
                              {item.filePath}
                            </span>
                            <span className="font-mono text-2xs text-txt-faint">
                              {rangeLabel(item.startLine, item.endLine)}
                            </span>
                          </span>
                          <span className="mt-0.5 line-clamp-2 block text-xs leading-relaxed text-txt-mid">
                            {item.body}
                          </span>
                        </span>
                      </label>
                    </li>
                  ))}
                </ul>
              </details>
              <p className="mt-1.5 text-2xs leading-relaxed text-txt-lo">
                Each published comment includes the attribution line{" "}
                <code className="font-mono text-txt-mid">
                  {PUBLISH_ATTRIBUTION}
                </code>
                .
              </p>
              {selectionError ? (
                <p role="alert" className="mt-1 text-xs text-crit">
                  {selectionError}
                </p>
              ) : null}
            </>
          )}
        </div>

        {pending ? (
          <div
            role="group"
            aria-label="Confirm GitHub publish"
            className="rounded-md border border-acc-blue/40 bg-acc-blue/5 px-3 py-2.5"
          >
            <p className="text-sm leading-relaxed text-txt-hi">
              Publish{" "}
              <span className="font-semibold">
                {pending.commentCount}{" "}
                {pending.commentCount === 1 ? "comment" : "comments"}
              </span>{" "}
              to{" "}
              <span className="break-all font-mono text-xs text-txt-hi">
                {pending.request.pr}
              </span>{" "}
              using{" "}
              <span className="font-medium">
                {transportLabel(pending.request.transport ?? "gh")}
              </span>
              ?
            </p>
            <p className="mt-1 text-xs text-txt-lo">
              This posts directly to GitHub. Nothing has been posted yet.
            </p>
            <div className="mt-2 flex flex-wrap items-center gap-2">
              <button
                type="button"
                autoFocus
                onClick={confirmPublish}
                disabled={busy}
                className="focus-ring inline-flex min-h-11 items-center gap-1.5 rounded-md bg-[#62dfaa] px-3 text-sm font-semibold text-ink-950 disabled:opacity-50 sm:min-h-9"
              >
                {busy ? <IconSpinner size={14} className="animate-spin" /> : null}
                {busy
                  ? "Publishing…"
                  : `Publish ${pending.commentCount} ${
                      pending.commentCount === 1 ? "comment" : "comments"
                    }`}
              </button>
              <button
                type="button"
                onClick={() => setPending(null)}
                disabled={busy}
                className="focus-ring min-h-11 rounded-md px-3 text-sm text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi disabled:opacity-50 sm:min-h-9"
              >
                Cancel
              </button>
            </div>
          </div>
        ) : (
          <div>
            <button
              type="submit"
              disabled={busy || unresolved.length === 0}
              className="focus-ring inline-flex min-h-11 items-center gap-1.5 rounded-md border border-acc-green/50 bg-acc-green/10 px-3 text-sm font-medium text-txt-hi transition-colors hover:bg-acc-green/20 disabled:opacity-50 sm:min-h-9"
            >
              {busy ? <IconSpinner size={14} className="animate-spin" /> : null}
              {busy ? "Publishing…" : "Publish to GitHub…"}
            </button>
          </div>
        )}
      </form>

      {error ? (
        <div
          role="alert"
          className="mt-3 rounded-md border border-crit/40 bg-crit/10 px-3 py-2 text-sm text-crit"
        >
          <p className="whitespace-pre-wrap break-words">{error.message}</p>
          {errorHint ? (
            <p className="mt-1 text-xs leading-relaxed text-txt-mid">
              {errorHint}
            </p>
          ) : null}
          {shownError?.commentId ? (
            <p className="mt-1 break-all font-mono text-2xs text-txt-lo">
              Comment: {shownError.commentId}
            </p>
          ) : null}
          {shownError && shownError.coordinateErrors.length > 0 ? (
            <ul className="mt-1.5 space-y-1 text-xs leading-relaxed">
              {shownError.coordinateErrors.map((item) => (
                <li key={`${item.commentId}:${item.reason}`} className="break-words">
                  {coordinateErrorLine(item)}
                </li>
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}

      {result ? (
        <section
          aria-label="GitHub publish result"
          aria-live="polite"
          className="mt-3 rounded-md border border-ink-600 bg-ink-900 px-3 py-2.5"
        >
          <p className="text-sm font-semibold text-txt-hi">
            {publishStatusLabel(result.status)}
          </p>
          <p className="mt-0.5 text-sm leading-relaxed text-txt-mid">
            {publishResultSummary(result)}
          </p>
          {safeGitHubUrl(result.pr?.url) ? (
            <a
              href={safeGitHubUrl(result.pr?.url) ?? undefined}
              target="_blank"
              rel="noopener noreferrer"
              className="focus-ring mt-1 inline-flex min-h-11 items-center gap-1 text-xs text-acc-blue underline underline-offset-2 sm:min-h-0"
            >
              Open pull request on GitHub ↗
            </a>
          ) : null}
          <div className="mt-2 flex flex-wrap gap-x-3 gap-y-1 text-2xs tabular-nums text-txt-lo">
            <span>Posted {result.counts.posted}</span>
            <span>Already posted {result.counts.alreadyPosted}</span>
            <span>Skipped {result.counts.skipped}</span>
            <span>Failed {result.counts.failed}</span>
            <span>In progress {result.counts.inProgress}</span>
          </div>
          {result.results.length > 0 ? (
            <ul className="mt-2 divide-y divide-ink-700 border-t border-ink-700">
              {result.results.map((item) => {
                const comment = feedbackById.get(item.commentId);
                const url = safeGitHubUrl(item.url);
                return (
                  <li key={item.commentId} className="py-2">
                    <div className="flex flex-wrap items-center gap-2">
                      <Chip tone={resultTone(item.status)}>
                        {resultStatusLabel(item.status)}
                      </Chip>
                      <span className="min-w-0 break-all font-mono text-xs text-txt-mid">
                        {resultLocation(item, comment)}
                      </span>
                      {url ? (
                        <a
                          href={url}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="focus-ring ml-auto inline-flex min-h-11 items-center text-xs text-acc-blue underline underline-offset-2 sm:min-h-0"
                        >
                          Open on GitHub ↗
                        </a>
                      ) : null}
                    </div>
                    {comment ? (
                      <p className="mt-0.5 line-clamp-2 text-xs leading-relaxed text-txt-lo">
                        {comment.body}
                      </p>
                    ) : null}
                    {item.status === "failed" ? (
                      <p className="mt-1 whitespace-pre-wrap break-words text-xs text-crit">
                        {item.error ?? "GitHub did not accept this comment."}
                      </p>
                    ) : null}
                    {item.status === "skipped" ? (
                      <p className="mt-1 text-xs text-txt-lo">
                        {skipReasonLabel(item.reason)}
                      </p>
                    ) : null}
                    {item.status === "in_progress" ? (
                      <p className="mt-1 text-xs text-txt-lo">
                        Delivery is still in progress. Retry shortly.
                      </p>
                    ) : null}
                  </li>
                );
              })}
            </ul>
          ) : null}
          {canRetryPublish(result) && lastRequest ? (
            <button
              type="button"
              onClick={() => void runPublish(lastRequest)}
              disabled={busy}
              title="Retries failed or in-progress comments; already posted comments are not duplicated."
              className="focus-ring mt-2 inline-flex min-h-11 items-center gap-1.5 rounded-md border border-ink-500 px-3 text-xs font-medium text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi disabled:opacity-50 sm:min-h-8"
            >
              {busy ? <IconSpinner size={13} className="animate-spin" /> : null}
              {busy
                ? "Retrying…"
                : `Retry ${retryableCount(result)} ${
                    retryableCount(result) === 1 ? "comment" : "comments"
                  }`}
            </button>
          ) : null}
        </section>
      ) : null}
    </section>
  );
}
