import { useMemo, useState } from "react";
import type { Feedback } from "../types";
import {
  resolveComment,
  sendToAgent,
  submitReview,
  useAppliedNotes,
  useReview,
  useSessionStaleness,
} from "../lib/feedback";
import {
  evidenceOf,
  mergeEvidence,
  rangeLabel,
  type FeedbackEvidenceFields,
} from "../lib/feedback-evidence";
import { suggestedPR } from "../lib/github-publish";
import { useStack } from "../lib/api";
import { useRoute, navigate } from "../router";
import { routeToHash } from "../types";
import { Chip } from "../ui/kit";
import { StaleBadge } from "../components/StaleBadge";
import { IconComment, IconSpinner } from "../ui/icons";
import { FeedbackEvidencePanel, RichText } from "./layer/blocks";
import GitHubPublishPanel from "./comments/GitHubPublishPanel";

// All of the reviewer's comments for this session: the agent gate
// ("Send to agent", single per comment or batch-selected), the local submit
// action, and the explicit human-triggered GitHub PR publish flow. Apply
// notes and test evidence surface under their comments.
export default function CommentsPage() {
  useRoute(); // re-render on navigation
  const { projectID } = useRoute();
  const review = useReview();
  const appliedNotes = useAppliedNotes(review.session?.id ?? null);
  const staleness = useSessionStaleness(review.session?.id ?? null);
  const stackEntry = useStack();
  const [selected, setSelected] = useState<Set<string>>(new Set());

  const initialPR =
    stackEntry.status === "ready" ? suggestedPR(stackEntry.stack.pr) : "";

  const appliedByComment = useMemo(
    () => new Map(appliedNotes.map((note) => [note.commentId, note])),
    [appliedNotes],
  );

  if (review.status === "loading") {
    return (
      <div className="flex h-full items-center justify-center text-txt-faint">
        <IconSpinner size={20} className="animate-spin" />
      </div>
    );
  }

  const feedback = review.feedback;
  const unresolved = feedback.filter((f) => !f.resolved).length;

  const toggle = (id: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
  };

  const sendIds = async (ids: string[]) => {
    if (await sendToAgent(ids)) {
      setSelected(new Set());
    }
  };

  const evidenceFor = (item: Feedback) => {
    const note = appliedByComment.get(item.id);
    return mergeEvidence(
      note
        ? evidenceOf({
            appliedAt: note.appliedAt,
            appliedNote: note.note ?? note.appliedNote,
            testEvidence: note.testEvidence,
            verification: note.verification,
            verificationNote: note.verificationNote,
            verifiedAt: note.verifiedAt,
          })
        : undefined,
      evidenceOf(item as Feedback & FeedbackEvidenceFields),
    );
  };

  return (
    <div className="h-full min-w-0 flex-1 overflow-y-auto bg-[#0d0d0f]">
      <div className="mx-auto max-w-[900px] p-4 sm:p-6">
        <div className="flex flex-wrap items-center gap-2 sm:gap-3">
          <h1 className="text-[22px] font-bold text-txt-hi">Your comments</h1>
          <Chip tone="neutral">{feedback.length}</Chip>
          {unresolved > 0 ? <Chip tone="orange">{unresolved} unresolved</Chip> : null}
          {staleness.stale && staleness.staleness ? (
            <StaleBadge staleness={staleness.staleness} />
          ) : null}
          {selected.size > 0 ? (
            <button
              type="button"
              disabled={review.sending}
              onClick={() => void sendIds([...selected])}
              className="focus-ring flex min-h-11 items-center gap-1.5 rounded-md border border-acc-blue/40 bg-acc-blue/10 px-2.5 py-1 text-xs font-medium text-txt-hi transition-colors hover:bg-acc-blue/20 disabled:opacity-50 sm:min-h-9"
            >
              {review.sending ? <IconSpinner size={14} className="animate-spin" /> : null}
              Send selected ({selected.size})
            </button>
          ) : null}
          <button
            type="button"
            disabled={review.submitting}
            onClick={() => void submitReview()}
            className="focus-ring ml-auto flex min-h-11 items-center gap-1.5 rounded-md border border-acc-green/40 bg-acc-green/10 px-2.5 py-1 text-xs font-medium text-txt-hi transition-colors hover:bg-acc-green/20 disabled:opacity-50 sm:min-h-9"
          >
            {review.submitting ? <IconSpinner size={14} className="animate-spin" /> : null}
            Submit review
          </button>
        </div>
        {review.lastSent ? (
          <div className="mt-1 text-2xs text-acc-blue">
            Sent {review.lastSent.commentCount} comment
            {review.lastSent.commentCount === 1 ? "" : "s"} to the agent at {review.lastSent.at}
          </div>
        ) : null}
        {review.lastSubmit ? (
          <div className="mt-1 text-2xs text-txt-faint">
            Last submitted at {review.lastSubmit.at} · {review.lastSubmit.commentCount} comments
            sent to the agent
          </div>
        ) : null}

        {projectID && review.session && feedback.length > 0 ? (
          <GitHubPublishPanel
            key={`${projectID}:${review.session.id}`}
            projectID={projectID}
            sessionID={review.session.id}
            feedback={feedback}
            stale={staleness.stale}
            initialPR={initialPR}
          />
        ) : null}

        {feedback.length === 0 ? (
          <div className="mt-16 flex flex-col items-center justify-center px-4 text-center text-txt-faint">
            <IconComment size={28} />
            <div className="mt-3 text-sm">No comments yet</div>
            <div className="mt-1 text-xs">
              Click a diff line in the{" "}
              <button
                type="button"
                className="focus-ring rounded text-acc-blue underline underline-offset-2"
                onClick={() => navigate(routeToHash({ name: "files", projectID }))}
              >
                files view
              </button>{" "}
              to add one.
            </div>
          </div>
        ) : (
          <div className="mt-3 flex flex-col gap-2">
            {feedback.map((f) => {
              const target = rangeLabel(f.startLine, f.endLine);
              return (
                <article
                  key={f.id}
                  className="rounded-lg border border-ink-500 bg-ink-800 px-3 py-2.5"
                >
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <span
                      aria-hidden="true"
                      className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-[#cbb6ff] text-xs font-bold text-ink-950"
                    >
                      Y
                    </span>
                    <span className="text-sm font-medium text-txt-hi">You</span>
                    <span
                      title={f.filePath}
                      className="min-w-0 truncate text-xs text-[#cbb6ff]"
                    >
                      {target}
                    </span>
                    <span
                      title={f.filePath}
                      className="min-w-0 max-w-full truncate font-mono text-2xs text-txt-lo"
                    >
                      {f.filePath}
                    </span>
                    <span className="ml-auto flex flex-wrap items-center justify-end gap-1.5">
                      {f.resolved ? (
                        <Chip tone="green">Resolved ✓</Chip>
                      ) : f.sentAt ? (
                        <Chip tone="blue">Sent to agent ✓</Chip>
                      ) : (
                        <label className="flex min-h-11 cursor-pointer items-center gap-1.5 text-xs text-txt-mid sm:min-h-7">
                          <input
                            type="checkbox"
                            checked={selected.has(f.id)}
                            onChange={() => toggle(f.id)}
                            aria-label={`Select comment on ${f.filePath} ${target.toLowerCase()}`}
                            className="h-4 w-4 accent-acc-blue"
                          />
                          select
                        </label>
                      )}
                      {!f.resolved && !f.sentAt ? (
                        <button
                          type="button"
                          disabled={review.sending}
                          onClick={() => void sendIds([f.id])}
                          className="focus-ring min-h-11 rounded-md border border-ink-500 px-2.5 text-xs text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi disabled:opacity-50 sm:min-h-8"
                        >
                          Send to agent
                        </button>
                      ) : null}
                      {!f.resolved ? (
                        <button
                          type="button"
                          onClick={() => void resolveComment(f.id)}
                          className="focus-ring min-h-11 rounded-md border border-ink-500 px-2.5 text-xs text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi sm:min-h-8"
                        >
                          Resolve
                        </button>
                      ) : null}
                    </span>
                  </div>
                  <div className="mt-1.5">
                    <RichText
                      text={f.body}
                      ctx={{
                        filePath: f.filePath,
                        startLine: f.startLine,
                        endLine: f.endLine > f.startLine ? f.endLine : f.startLine,
                      }}
                    />
                  </div>
                  <FeedbackEvidencePanel
                    feedbackId={f.id}
                    evidence={evidenceFor(f)}
                    hint={`${f.filePath} ${target.toLowerCase()}`}
                  />
                </article>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
