import { useReview } from "../../lib/feedback";
import { useHunks } from "../../lib/hunk-questions";
import type { HunkQuestion } from "../../lib/feedback-evidence";
import { QuestionThread, type QuestionVariant } from "./blocks";

/**
 * Self-contained questions/answers surface for one hunk. Hunk review views
 * can mount this directly with the hunk id, or pass the hunk's questions
 * they already fetched; the panel polls the session hunks endpoint so agent
 * answers appear without a reload.
 */
export function HunkQuestions({
  hunkID,
  sessionID,
  questions,
  filePath,
  variant = "panel",
}: {
  hunkID: string;
  sessionID?: string | null;
  /** Questions already present on the parent's hunk payload. */
  questions?: HunkQuestion[];
  filePath?: string;
  variant?: QuestionVariant;
}) {
  const review = useReview();
  const sid = sessionID ?? review.session?.id ?? null;
  const state = useHunks(questions ? null : sid);
  const hunk = state.hunks.find((h) => h.id === hunkID);
  return (
    <section aria-label="Hunk questions and answers">
      <QuestionThread
        sessionID={sid}
        hunkID={hunkID}
        questions={questions ?? hunk?.questions ?? []}
        filePath={filePath ?? hunk?.filePath}
        variant={variant}
      />
    </section>
  );
}

export default HunkQuestions;
