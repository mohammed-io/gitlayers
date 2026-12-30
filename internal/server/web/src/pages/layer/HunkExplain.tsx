import { useState } from "react";
import { useAnswerStream } from "../../lib/answer-stream";
import { EXPLAIN_QUESTION } from "../../lib/explain-hunk";
import { useReview } from "../../lib/feedback";
import { questionState, type HunkQuestion } from "../../lib/feedback-evidence";
import { askHunkQuestion } from "../../lib/hunk-questions";
import { IconSpark } from "../../ui/icons";
import { RichText } from "./blocks";

/**
 * Explain for one hunk. Renders into the card's wrapping name row: the pill
 * sits beside the file name, the answer takes the full width under it.
 */
export function HunkExplain({ hunkID, filePath, question }: { hunkID: string; filePath: string; question?: HunkQuestion }) {
  const sessionID = useReview().session?.id ?? null;
  const [sending, setSending] = useState(false);
  const [sendFailed, setSendFailed] = useState(false);
  const answered = !!question && questionState(question) === "answered";
  const stream = useAnswerStream(question?.id ?? "", !!question?.answering && !answered);
  const text = answered ? question.answer?.body ?? "" : stream.text;
  const failed = sendFailed ? "Could not send the request." : stream.error || question?.error;
  const waiting = sending || (!!question && !answered && !failed);

  const explain = async () => {
    setSending(true);
    setSendFailed(false);
    setSendFailed(!(await askHunkQuestion(sessionID, hunkID, EXPLAIN_QUESTION)));
    setSending(false);
  };

  return (
    <>
      {!answered ? (
        <button
          type="button"
          onClick={() => void explain()}
          disabled={!sessionID || waiting}
          title="Explain this hunk with AI"
          className="focus-ring group ml-auto inline-flex min-h-11 shrink-0 items-center gap-1.5 rounded-full bg-[#cbb6ff]/[0.14] pl-2.5 pr-3 text-xs font-semibold text-[#dccfff] transition-colors duration-200 hover:bg-[#cbb6ff] hover:text-[#1d1533] disabled:pointer-events-none sm:min-h-7"
        >
          <span
            className={`flex transition-transform duration-300 ease-out group-hover:rotate-90 group-hover:scale-110 motion-reduce:transition-none ${waiting ? "animate-pulse motion-reduce:animate-none" : ""}`}
          >
            <IconSpark size={13} />
          </span>
          {waiting ? "Explaining" : failed ? "Try again" : "Explain"}
        </button>
      ) : null}
      {text ? (
        <div className="basis-full text-sm leading-relaxed text-txt-mid" aria-busy={!answered}>
          <RichText text={text} suggestions={false} ctx={{ filePath }} />
        </div>
      ) : waiting ? (
        <div role="status" className="flex basis-full animate-pulse flex-col gap-1.5 py-1 motion-reduce:animate-none">
          <span className="sr-only">Writing the explanation</span>
          <span className="h-2 w-full rounded-full bg-[#cbb6ff]/20" />
          <span className="h-2 w-3/5 rounded-full bg-[#cbb6ff]/20" />
        </div>
      ) : null}
      {failed ? <p role="alert" className="basis-full text-xs leading-5 text-crit">Not explained: {failed}</p> : null}
    </>
  );
}
