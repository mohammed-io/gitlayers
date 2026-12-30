import { openSettings } from "../../lib/settings-route";
import { useAnswerStream } from "../../lib/answer-stream";
import { IconSpinner } from "../../ui/icons";
import { lazy, Suspense, useId, useState } from "react";
import type { ReviewFinding } from "../../types";
import { projectIDFromHash } from "../../lib/api";
import { keys, queryClient } from "../../lib/query";
import { useReview, verifyFeedback } from "../../lib/feedback";
import { askHunkQuestion } from "../../lib/hunk-questions";
import {
  effectiveVerification,
  formatWhen,
  mergeEvidence,
  questionState,
  rangeLabel,
  verificationLabel,
  type FeedbackEvidence,
  type FeedbackEvidenceFields,
  type HunkQuestion,
} from "../../lib/feedback-evidence";
import { Chip } from "../../ui/kit";
import { IconChevronDown } from "../../ui/icons";
import { highlight } from "./Syntax";
import { findingKind, isSimplification, type FindingContext } from "./finding-context";

// ---------- comment / finding panels ----------
//
// DOM blocks anchored under their diff rows by the canvas renderer (and by
// the comments/history pages for full-comment bodies). Row painting itself
// lives in components/canvas — nothing here renders diff rows.

/** Inline reviewer comments rendered under the anchored diff line. */
export interface CommentDisplay extends FeedbackEvidenceFields {
  id: string;
  filePath: string;
  startLine: number;
  endLine: number;
  body: string;
  resolved: boolean;
  /** Set once the comment was sent to the review agent. */
  sentAt?: string;
}

// ---------- agent work evidence + human verification ----------

/**
 * Feedback verification evidence (REVIEW-API.md): the agent's apply note and
 * test evidence stay visually separate from the reviewer's verdict, and the
 * human-only Verify/Reopen actions write through the session API.
 */
export function FeedbackEvidencePanel({
  feedbackId,
  evidence,
  onVerify,
  hint,
}: {
  feedbackId?: string;
  evidence: FeedbackEvidence | FeedbackEvidenceFields;
  /** Override the write call (defaults to the session API in lib/feedback). */
  onVerify?: (
    id: string,
    status: "verified" | "reopened",
    note?: string,
  ) => Promise<boolean>;
  /** Context for the note input's accessible name (file path or range). */
  hint?: string;
}) {
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState<"verified" | "reopened" | null>(null);
  const [error, setError] = useState<string | null>(null);
  const noteId = useId();
  const normalized = mergeEvidence(evidence, evidence);
  const status = effectiveVerification(normalized);
  const hasApplied = !!(
    normalized.appliedAt ||
    normalized.appliedNote ||
    normalized.testEvidence ||
    status
  );
  if (!hasApplied && !normalized.verificationNote) return null;

  const act = async (decision: "verified" | "reopened") => {
    if (!feedbackId || busy) return;
    setBusy(decision);
    setError(null);
    try {
      const verify = onVerify ?? verifyFeedback;
      const ok = await verify(feedbackId, decision, note.trim() || undefined);
      if (ok) {
        setNote("");
      } else {
        setError(
          decision === "verified"
            ? "Couldn't verify this change. Retry when the server is reachable."
            : "Couldn't reopen this comment. Retry when the server is reachable.",
        );
      }
    } catch {
      setError("Couldn't save your verification. Retry when the server is reachable.");
    } finally {
      setBusy(null);
    }
  };

  return (
    <section
      aria-label="Agent work and verification"
      className="mt-2 rounded-md border border-ink-600 bg-[#131316] px-2.5 py-2"
    >
      {normalized.appliedNote ? (
        <div>
          <div className="text-2xs font-semibold uppercase tracking-wide text-txt-lo">
            Agent applied
          </div>
          <p className="mt-0.5 whitespace-pre-wrap text-[13px] leading-relaxed text-txt-mid">
            {normalized.appliedNote}
          </p>
        </div>
      ) : null}
      {normalized.testEvidence ? (
        <div className="mt-1.5">
          <div className="text-2xs font-semibold uppercase tracking-wide text-txt-lo">
            Test evidence
          </div>
          <pre className="mt-0.5 whitespace-pre-wrap break-words font-mono text-[12px] leading-[20px] text-txt-mid">
            {normalized.testEvidence}
          </pre>
        </div>
      ) : null}
      {status ? (
        <div className="mt-2 flex flex-wrap items-center gap-2">
          <Chip
            tone={
              status === "verified"
                ? "green"
                : "orange"
            }
          >
            {verificationLabel(status)}
          </Chip>
          {status === "verified" && normalized.verifiedAt ? (
            <time
              dateTime={normalized.verifiedAt}
              title={normalized.verifiedAt}
              className="text-2xs text-txt-faint"
            >
              Verified {formatWhen(normalized.verifiedAt)}
            </time>
          ) : null}
        </div>
      ) : null}
      {normalized.verificationNote ? (
        <p className="mt-1.5 border-l-2 border-ink-500 pl-2 text-[13px] leading-relaxed text-txt-mid">
          <span className="text-2xs font-medium text-txt-lo">Your note: </span>
          {normalized.verificationNote}
        </p>
      ) : null}
      {hasApplied && feedbackId && status ? (
        <div className="mt-2 border-t border-ink-600 pt-2">
          <label htmlFor={noteId} className="sr-only">
            Verification note{hint ? ` for ${hint}` : ""}
          </label>
          <input
            id={noteId}
            type="text"
            value={note}
            disabled={busy !== null}
            onChange={(e) => setNote(e.target.value)}
            placeholder="Optional verification note"
            className="focus-ring mb-2 w-full rounded-md border border-ink-500 bg-ink-900 px-2 py-1.5 text-base text-txt-hi placeholder:text-txt-mid disabled:opacity-60 sm:text-sm"
          />
          <div className="flex flex-wrap items-center gap-2">
            {status !== "verified" ? (
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void act("verified")}
                className="focus-ring min-h-11 rounded-md border border-acc-green/50 bg-acc-green/10 px-3 text-xs font-medium text-acc-green transition-colors hover:bg-acc-green/20 disabled:opacity-50 sm:min-h-8"
              >
                {busy === "verified" ? "Verifying…" : "Verify"}
              </button>
            ) : null}
            {status !== "reopened" ? (
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void act("reopened")}
                className="focus-ring min-h-11 rounded-md border border-ink-500 px-3 text-xs font-medium text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi disabled:opacity-50 sm:min-h-8"
              >
                {busy === "reopened" ? "Reopening…" : "Reopen"}
              </button>
            ) : null}
          </div>
          {error ? (
            <div role="alert" className="mt-1.5 text-2xs text-crit">
              {error}
            </div>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}

/**
 * Saved reviewer comment, styled to match the approved lavender composer:
 * same card surface, lavender identity and range label, with Resolve /
 * "Send to agent" as quiet footer actions and verification evidence below
 * the body.
 */
export function CommentBlock({
  comment,
  onResolve,
  onSend,
}: {
  comment: CommentDisplay;
  onResolve?: (id: string) => void;
  onSend?: (id: string) => void;
}) {
  const review = useReview();
  // DiffViewer builds lightweight CommentDisplay rows; pick up the live
  // session feedback (polled every 2s) so evidence/verification fields and
  // resolved/sent state stay fresh inline without touching the renderer.
  const live = review.feedback.find((f) => f.id === comment.id) as
    | (FeedbackEvidenceFields & {
        resolved?: boolean;
        sentAt?: string;
      })
    | undefined;
  const evidence = mergeEvidence(comment, live);
  const resolved = live?.resolved ?? comment.resolved;
  const sentAt = live?.sentAt ?? comment.sentAt;
  const target = rangeLabel(comment.startLine, comment.endLine);

  return (
    <div
      className={`mx-2 my-2 max-w-3xl overflow-hidden rounded-lg border bg-ink-800 sm:ml-20 ${
        resolved ? "border-acc-green/35" : "border-ink-500"
      }`}
    >
      <div className="flex flex-wrap items-center gap-2 px-3 pt-3">
        <span
          aria-hidden="true"
          className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-[#cbb6ff] text-xs font-bold text-ink-950"
        >
          Y
        </span>
        <span className="text-sm font-medium text-txt-hi">You</span>
        <span
          title={comment.filePath}
          className="min-w-0 truncate text-xs text-[#cbb6ff]"
        >
          {target}
        </span>
        <span className="ml-auto flex flex-wrap items-center justify-end gap-1.5">
          {resolved ? (
            <span className="inline-flex items-center gap-1 rounded border border-acc-green/40 bg-acc-green/10 px-1.5 py-px text-2xs font-medium text-acc-green">
              Resolved ✓
            </span>
          ) : sentAt ? (
            <span className="inline-flex items-center gap-1 rounded border border-acc-blue/40 bg-acc-blue/10 px-1.5 py-px text-2xs font-medium text-acc-blue">
              Sent to agent ✓
            </span>
          ) : onSend ? (
            <button
              type="button"
              onClick={() => onSend(comment.id)}
              className="focus-ring min-h-11 rounded-md border border-ink-500 px-2.5 text-xs font-medium text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi sm:min-h-8"
            >
              Send to agent
            </button>
          ) : null}
          {!resolved && onResolve ? (
            <button
              type="button"
              onClick={() => onResolve(comment.id)}
              className="focus-ring min-h-11 rounded-md px-2.5 text-xs font-medium text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi sm:min-h-8"
            >
              Resolve
            </button>
          ) : null}
        </span>
      </div>
      <div className="px-3 pb-3 pt-2">
        <RichText
          text={comment.body}
          ctx={{
            filePath: comment.filePath,
            startLine: comment.startLine,
            endLine:
              comment.endLine > comment.startLine
                ? comment.endLine
                : comment.startLine,
          }}
        />
        <FeedbackEvidencePanel
          feedbackId={comment.id}
          evidence={evidence}
          hint={`${comment.filePath} ${target.toLowerCase()}`}
        />
      </div>
    </div>
  );
}

// ---------- hunk questions and agent answers ----------

/** Layout wrapper for question cards: inline under a diff vs embedded panel. */
export type QuestionVariant = "inline" | "panel";

const questionCardClass = (variant: QuestionVariant) =>
  variant === "panel"
    ? "rounded-lg border border-ink-600 bg-ink-800"
    : "mx-2 my-2 max-w-3xl overflow-hidden rounded-lg border border-ink-500 bg-ink-800 sm:ml-20";

/** One reviewer question on a hunk plus the agent's answer when it lands. */
export function QuestionBlock({
  question,
  filePath,
  variant = "inline",
}: {
  question: HunkQuestion;
  /** Optional anchor context for rendering code fences in the answer. */
  filePath?: string;
  variant?: QuestionVariant;
}) {
  const answered = questionState(question) === "answered";
  const stream = useAnswerStream(question.id, !!question.answering && !answered);
  const text = answered ? question.answer?.body ?? "" : stream.text;
  const failed = stream.error || question.error;
  return (
    <article aria-label="Hunk question" className={`${questionCardClass(variant)} flex flex-col gap-2 px-3 py-2.5`}>
      <p className="whitespace-pre-wrap break-words text-sm font-medium leading-5 text-txt-hi">
        <span aria-hidden="true" className="mr-2 inline-block size-1.5 -translate-y-0.5 rounded-full bg-[#cbb6ff]" />
        <span className="sr-only">You asked: </span>
        {question.body}
      </p>
      {text ? (
        <div className="text-sm" aria-busy={!answered}>
          <RichText text={text} suggestions={false} ctx={filePath ? { filePath } : undefined} />
        </div>
      ) : null}
      {failed ? (
        <div role="alert" className="text-xs leading-5">
          <p className="text-crit">Not answered: {failed}</p>
          <button type="button" onClick={() => openSettings()} className="focus-ring min-h-11 rounded text-acc-blue underline underline-offset-2 sm:min-h-0">
            Check the Describe model in Settings
          </button>
        </div>
      ) : answered ? (
        question.forked === false ? <p className="text-2xs text-txt-lo">Answered without the review's earlier context.</p> : null
      ) : (
        <p role="status" className="flex items-center gap-1.5 text-xs text-txt-lo">
          <IconSpinner size={12} />
          {text ? "Writing…" : question.answering ? "Reading the change…" : "Sent. No answer is being written yet…"}
        </p>
      )}
    </article>
  );
}

/** Reviewer question composer for a single hunk. */
export function QuestionComposer({
  onAsk,
  label = "Ask about this hunk",
  placeholder = "Why? What could break?",
  variant = "inline",
}: {
  onAsk: (question: string) => Promise<boolean>;
  label?: string;
  placeholder?: string;
  variant?: QuestionVariant;
}) {
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inputId = useId();
  const submit = async () => {
    const text = draft.trim();
    if (!text || busy) return;
    setBusy(true);
    setError(null);
    try {
      const ok = await onAsk(text);
      if (ok) {
        setDraft("");
      } else {
        setError("Couldn't send this question. Check the review connection and retry.");
      }
    } catch {
      setError("Couldn't send this question. Check the review connection and retry.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <div className={`${questionCardClass(variant)} flex gap-1 py-1 pl-3 pr-1 focus-within:border-[#cbb6ff] ${variant === "panel" ? "flex-col" : "items-end"}`}>
        <label htmlFor={inputId} className="sr-only">{label}</label>
        <textarea
          id={inputId}
          value={draft}
          disabled={busy}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) {
              e.preventDefault();
              void submit();
            }
          }}
          rows={1}
          placeholder={placeholder}
          className={`max-h-32 min-w-0 resize-none bg-transparent py-2 text-base leading-5 text-txt-hi outline-none [field-sizing:content] placeholder:text-txt-lo sm:text-sm ${variant === "panel" ? "min-h-9 w-full" : "min-h-9 flex-1 self-center"}`}
        />
        <button
          type="submit"
          title="Ask (Enter)"
          disabled={!draft.trim() || busy}
          className="focus-ring inline-flex h-9 shrink-0 items-center gap-1.5 self-end rounded-md bg-[#62dfaa] px-2.5 text-xs font-semibold text-ink-950 disabled:bg-ink-700 disabled:text-txt-lo sm:h-8"
        >
          {busy ? <IconSpinner size={12} /> : null}
          Ask AI
        </button>
      </div>
      {error ? (
        <p role="alert" className="mt-1 text-2xs text-crit">{error}</p>
      ) : null}
    </form>
  );
}

/**
 * Questions + answers + ask form for one hunk. Parent surfaces pass the
 * hunk's questions from the hunks payload; asking posts to the human-only
 * endpoint and refreshes the session's hunks poll.
 */
export function QuestionThread({
  sessionID,
  hunkID,
  questions,
  filePath,
  onAsked,
  variant = "inline",
}: {
  sessionID?: string | null;
  hunkID: string;
  questions: HunkQuestion[];
  filePath?: string;
  onAsked?: (question: HunkQuestion) => void;
  variant?: QuestionVariant;
}) {
  const review = useReview();
  const sid = sessionID ?? review.session?.id ?? null;
  return (
    <div className={variant === "panel" ? "space-y-2" : undefined}>
      {questions.map((q) => (
        <QuestionBlock key={q.id} question={q} filePath={filePath} variant={variant} />
      ))}
      <QuestionComposer
        variant={variant}
        onAsk={async (text) => {
          const result = await askHunkQuestion(sid, hunkID, text);
          if (!result) return false;
          onAsked?.(result.question);
          return true;
        }}
      />
    </div>
  );
}

// ---------- review findings (pipeline bot comments) ----------

const SEVERITY_TONE: Record<string, { text: string; border: string; bg: string; chip: "red" | "orange" | "yellow" | "neutral" }> = {
  critical: { text: "text-crit", border: "border-l-crit", bg: "bg-[#2b1618]", chip: "red" },
  major: { text: "text-major", border: "border-l-major", bg: "bg-[#2b1f14]", chip: "orange" },
  minor: { text: "text-minor", border: "border-l-minor", bg: "bg-[#282414]", chip: "yellow" },
  trivial: { text: "text-txt-faint", border: "border-l-ink-500", bg: "bg-[#191922]", chip: "neutral" },
};

const FINDING_LABEL_TONE: Record<string, "red" | "orange" | "blue" | "green" | "neutral"> = {
  Critical: "red",
  "Needs author action": "orange",
  Correctness: "blue",
  "Quick win": "green",
};

export function severityTone(severity: string) {
  return SEVERITY_TONE[severity] ?? SEVERITY_TONE.trivial;
}

// ---------- rich bodies: prose + suggested-change code blocks ----------

/** Guess a highlight language from the file path (for unlabeled fences). */
function langFromPath(path: string): string {
  const ext = path.slice(path.lastIndexOf(".") + 1).toLowerCase();
  const map: Record<string, string> = {
    ts: "typescript", tsx: "typescript", js: "javascript", jsx: "javascript",
    rb: "ruby", go: "go", py: "python", rs: "rust", sql: "sql", sh: "bash",
    yml: "yaml", yaml: "yaml", json: "json", css: "css", erb: "ruby",
  };
  return map[ext] ?? "";
}

/**
 * "Apply changes" for a suggested-change code block: replaces the anchored
 * line range in the working tree via the server, then the stack refreshes
 * with the applied edit on the next poll.
 */
export function SuggestionBlock({
  code,
  lang,
  filePath,
  startLine,
  endLine,
}: {
  code: string;
  lang: string;
  filePath?: string;
  startLine: number;
  endLine: number;
}) {
  const [state, setState] = useState<"idle" | "saving" | "applied" | "error">("idle");
  const [err, setErr] = useState<string | null>(null);
  const canApply = !!filePath && startLine >= 1 && endLine >= startLine;
  const [copyLabel, setCopyLabel] = useState("Copy");
  const apply = async () => {
    if (!canApply || state === "saving") return;
    setState("saving");
    setErr(null);
    try {
      const projectID = projectIDFromHash();
      const res = await fetch(`/api/projects/${projectID}/apply-suggestion`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ filePath, startLine, endLine, code }),
      });
      if (!res.ok) throw new Error((await res.text()).trim() || `Apply failed (${res.status})`);
      setState("applied");
      // The working tree changed under us — reload the stack now instead
      // of waiting for the revision poll; it re-records the baseline.
      if (projectID) {
        void queryClient.invalidateQueries({
          queryKey: keys.stack(projectID),
        });
      }
    } catch (error) {
      setState("error");
      setErr(error instanceof Error ? error.message : "Unable to apply the suggestion.");
    }
  };
  return (
    <div className="mt-1.5 overflow-hidden rounded-md border border-acc-green/30">
      <div className="flex items-center gap-1.5 bg-[#12261a] px-2 py-1 text-2xs font-medium text-acc-green">
        <span className="mr-auto">Suggested change</span>
        {code && <button type="button" className="focus-ring min-h-8 px-2" onClick={async()=>{
          try { await navigator.clipboard.writeText(code); setCopyLabel("Copied"); }
          catch { setCopyLabel("Select code to copy"); }
        }}>{copyLabel}</button>}
        {canApply && <button
          type="button"
          onClick={() => void apply()}
          disabled={!canApply || state === "saving" || state === "applied"}
          title={canApply ? "Write this suggestion into the file" : "No file/line to anchor this suggestion to"}
          className={`min-h-8 rounded border px-2 py-px font-medium transition-colors ${
            state === "applied"
              ? "border-acc-green/40 text-acc-green/70"
              : "border-acc-green/60 text-acc-green hover:bg-acc-green/10 disabled:pointer-events-none disabled:opacity-40"
          }`}
        >
          {state === "applied" ? "Applied ✓" : state === "saving" ? "Applying…" : "Apply changes"}
        </button>}
      </div>
      <pre className="overflow-x-auto bg-[#0f1512] px-2 py-1.5 font-mono text-[12px] leading-[20px] text-[#c9d1d9]">
        {code ? highlight(code, lang || (filePath ? langFromPath(filePath) : "")) : "Delete the selected lines"}
      </pre>
      {state === "error" ? <div className="bg-[#12261a] px-3 py-1 text-2xs text-crit">{err}</div> : null}
    </div>
  );
}

const MarkdownBody = lazy(() => import("../../components/GithubMarkdown"));

/** Only explicit suggestion fences can offer a local edit. */
export function RichText({
  text,
  ctx,
  suggestions = true,
}: {
  text: string;
  ctx?: { filePath?: string; startLine?: number; endLine?: number };
  /** False for agent answers/questions where a fence is evidence, not a patch. */
  suggestions?: boolean;
}) {
  return <Suspense fallback={<div className="whitespace-pre-wrap break-words text-sm">{text}</div>}>
    <MarkdownBody text={text} suggestionPath={ctx?.filePath}
      suggestionStart={suggestions ? ctx?.startLine : undefined}
      suggestionEnd={suggestions ? ctx?.endLine : undefined} />
  </Suspense>;
}

/** Tone for optional-advice findings: advice, not a defect report. */
const SIMPL_TONE = {
  text: "text-acc-blue",
  border: "border-l-acc-blue",
  bg: "bg-[#121a26]",
  chip: "blue" as const,
};

function statusTone(status: string): string {
  return status === "Needs author action" ? "text-major" : "text-txt-faint";
}

/** Pipeline finding rendered inline under the diff line it reports (and in
 * the overview's grouped list, where it also shows a code-context preview).
 *
 * Hierarchy, top to bottom: severity + kind + location first, title, a
 * concise lead from the detail, then progressive disclosure — supporting
 * labels and the full detail (evidence, remediation, suggested changes)
 * behind a toggle. Simplifications render as advice, visually separate from
 * defects. */
export function FindingBlock({
  finding,
  showLine,
  showFile,
  context,
  onOpen,
}: {
  finding: ReviewFinding;
  /** Show the reported line (off when the block sits under that line). */
  showLine?: boolean;
  /** Show the file path (off when the block sits inside that file's card). */
  showFile?: boolean;
  /** Code-context rows from the parsed diff, when the line is rendered. */
  context?: FindingContext | null;
  /** When set, the location becomes a keyboard-reachable jump control. */
  onOpen?: () => void;
}) {
  const [open, setOpen] = useState(false);
  const detailId = useId();
  const simpl = isSimplification(finding);
  const kind = findingKind(finding);
  const tone = simpl ? SIMPL_TONE : severityTone(finding.severity);

  // Concise default explanation: the detail's first paragraph (or the prose
  // before its first code fence). Everything past it — and any lead long
  // enough to stop scanning — waits behind Details.
  const detail = finding.detail.trim();
  const fenceAt = detail.indexOf("```");
  const paraAt = detail.indexOf("\n\n");
  const leadAt =
    fenceAt !== -1 && (paraAt === -1 || fenceAt < paraAt) ? fenceAt : paraAt === -1 ? detail.length : paraAt;
  const lead = detail.slice(0, leadAt).trim();
  const hasMore = lead.length < detail.length || lead.length > 180;

  // Supporting labels — the kind already sits in the header, the rest are
  // triage hints that don't need to clutter the default view.
  const supportLabels = kind ? finding.labels.filter((l) => l !== kind) : finding.labels;

  const where = [
    showFile ? finding.file : null,
    (showLine || !showFile) && finding.line ? `Line ${finding.line}` : null,
  ]
    .filter(Boolean)
    .join(" · ");

  // File-level findings (line 0) still jump — to the whole file.
  const openLabel = finding.line
    ? `Open ${finding.file} at line ${finding.line} in the diff`
    : `Open ${finding.file} in the diff`;

  return (
    <div className={`min-w-0 break-words rounded-lg border border-ink-500 bg-ink-800 px-4 py-3 ${showFile ? "my-2" : "mx-2 my-3 max-w-3xl sm:ml-20"}`}>
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-txt-mid">
        <span className={`inline-flex shrink-0 items-center gap-1.5 font-medium capitalize ${simpl || finding.severity === "trivial" ? "text-txt-mid" : tone.text}`}>
          <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            {simpl ? <path d="M7 13C7 11 4 10 4 7a6 6 0 1 1 12 0c0 3-3 4-3 6H7Zm1 3h4m-3 2h2"/> : <path d="M10 2 19 18H1L10 2Zm0 6v4m0 3v.1"/>}
          </svg>
          {simpl ? "Simplification" : finding.severity}
        </span>
        {kind && <span>{kind}</span>}
        {where ? (
          onOpen ? (
            <button
              type="button"
              onClick={onOpen}
              aria-label={openLabel}
              className="focus-ring min-w-0 max-w-full rounded font-mono text-[11px] text-acc-blue hover:underline"
            >
              <span className="block truncate" title={finding.file}>
                {where}
              </span>
            </button>
          ) : (
            <span className="min-w-0 truncate font-mono text-[11px] text-txt-mid" title={finding.file}>
              {where}
            </span>
          )
        ) : onOpen ? (
          <button
            type="button"
            onClick={onOpen}
            aria-label={openLabel}
            className="focus-ring shrink-0 rounded font-mono text-[11px] text-acc-blue hover:underline"
          >
            entire file
          </button>
        ) : null}
        <span className="ml-auto">Reviewer bot</span>
      </div>

      <p className="mt-2 max-w-prose text-sm font-semibold leading-5 text-txt-hi">{finding.title}</p>

      {/* Default view: the lead only, clamped. Expanded: the full detail
          (which repeats the lead), so the paragraph never renders twice. */}
      {lead && !open ? (
        <p className={`mt-1 max-w-prose text-sm leading-relaxed text-txt-mid ${hasMore ? "line-clamp-3" : ""}`}>
          {lead}
        </p>
      ) : null}

      {context && context.rows.length > 0 ? (
        <pre
          aria-label={`Code context around line ${finding.line} of ${finding.file}`}
          className="mt-1.5 overflow-x-auto rounded-md border border-ink-700 bg-[#0f0f13] py-1 font-mono text-[11px] leading-[18px]"
        >
          {context.rows.map((r, i) => (
            <div
              key={i}
              className={`flex ${r.anchor ? "bg-acc-blue/10" : ""}`}
            >
              <span className="w-10 shrink-0 select-none pr-2 text-right text-[10px] text-txt-faint">{r.no}</span>
              <span
                aria-hidden="true"
                className={`w-3 shrink-0 select-none ${
                  r.kind === "add" ? "text-acc-green" : r.kind === "del" ? "text-crit" : "text-transparent"
                }`}
              >
                {r.kind === "add" ? "+" : r.kind === "del" ? "−" : " "}
              </span>
              <code className="whitespace-pre pr-3 text-[#c9d1d9]">
                {highlight(r.code, langFromPath(finding.file))}
              </code>
            </div>
          ))}
        </pre>
      ) : null}

      <div className="mt-2 flex flex-wrap items-center justify-between gap-2 text-xs">
      <span className={statusTone(finding.status)}>{finding.status}</span>
      {hasMore || supportLabels.length ? (
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          aria-expanded={open}
          aria-controls={detailId}
          className="focus-ring inline-flex min-h-11 items-center gap-1 rounded font-medium text-[#add4ff] hover:underline sm:min-h-6"
        >
          <IconChevronDown
            size={12}
            aria-hidden="true"
            className={`transition-transform ${open ? "" : "-rotate-90"}`}
          />
          {open ? "Hide details" : "Details"}
        </button>
      ) : null}

      </div>
      {open ? (
        <div id={detailId}>
          {detail ? (
            <RichText
              text={finding.detail}
              ctx={{ filePath: finding.file, startLine: finding.line, endLine: finding.line }}
            />
          ) : null}
          {supportLabels.length > 0 ? (
            <div className="mt-1.5 flex flex-wrap gap-1.5">
              {supportLabels.map((l) => (
                <Chip key={l} tone={FINDING_LABEL_TONE[l] ?? "neutral"}>
                  {l}
                </Chip>
              ))}
            </div>
          ) : null}
          <div className="mt-1.5 font-mono text-[10px] text-txt-faint">{finding.id}</div>
        </div>
      ) : null}
    </div>
  );
}
