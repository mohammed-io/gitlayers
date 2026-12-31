import { useEffect, useState } from "react";
import { useProjectID, queryClient } from "./query";
import { useReview } from "./feedback";
import { isRemote } from "./remote.ts";

/** The answer to one question as it is written, over server-sent events. */
export function useAnswerStream(questionID: string, active: boolean) {
  const projectID = useProjectID();
  const sessionID = useReview().session?.id;
  const [state, setState] = useState({ text: "", error: "" });

  useEffect(() => {
    // A phone link carries no streams: the answer arrives with the next poll.
    if (isRemote || !active || !projectID || !sessionID) return;
    const source = new EventSource(
      `/api/projects/${projectID}/sessions/${sessionID}/questions/${questionID}/stream`,
    );
    const data = (event: Event) => JSON.parse((event as MessageEvent).data) as { text?: string; error?: string };
    const finish = () => {
      source.close();
      void queryClient.invalidateQueries({ queryKey: ["hunks", projectID, sessionID] });
    };
    // The server replays the text so far on reconnect, so start from empty.
    source.onopen = () => setState({ text: "", error: "" });
    source.addEventListener("delta", (e) => setState((s) => ({ ...s, text: s.text + (data(e).text ?? "") })));
    source.addEventListener("done", (e) => {
      setState({ text: data(e).text ?? "", error: "" });
      finish();
    });
    source.addEventListener("failed", (e) => {
      setState((s) => ({ ...s, error: data(e).error || "The answer could not be written." }));
      finish();
    });
    return () => source.close();
  }, [active, projectID, sessionID, questionID]);

  return state;
}
