/** What the Explain button asks. It is a hunk question, so it runs on the Summaries session. */
export const EXPLAIN_QUESTION =
  "Explain this change in one sentence of at most 25 words: what it does and why. No caveats, lists, code, sign-off or emoji, even if other instructions ask for them.";

/** Splits a hunk's questions into its latest explanation request and the reviewer's own. */
export function splitExplain<Q extends { body: string }>(questions: Q[]): { explain?: Q; asked: Q[] } {
  return {
    explain: [...questions].reverse().find((q) => q.body === EXPLAIN_QUESTION),
    asked: questions.filter((q) => q.body !== EXPLAIN_QUESTION),
  };
}
