/** A run is under way: pending is a run still being set up. */
export function isGenerating(overall: string): boolean {
  return overall === "running" || overall === "pending";
}

/** What to say about a pass that has not started. It is only "queued" while
 * a run is under way; a view with its own generate button says nothing otherwise. */
export function pendingPass(overall: string, hasOwnAction: boolean): "queued" | "not-run" | "hidden" {
  if (isGenerating(overall)) return "queued";
  return hasOwnAction ? "hidden" : "not-run";
}
