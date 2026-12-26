// What GitHub would say about merging this pull request, as one pure decision.
import type { PullDetail } from "./pull-detail.ts";

export type MergeStatus = {
  icon: "check" | "cross" | "lock" | "clock" | "draft" | "merged" | "closed";
  tone: "green" | "gray" | "red" | "amber" | "purple";
  title: string;
  detail: string;
  canMerge: boolean;
};

const status = (
  icon: MergeStatus["icon"],
  tone: MergeStatus["tone"],
  title: string,
  detail: string,
  canMerge = false,
): MergeStatus => ({ icon, tone, title, detail, canMerge });

export function mergeStatus(pull: PullDetail): MergeStatus {
  const failing = pull.checks.some((c) => c.state === "failure");
  const running = pull.checks.some((c) => c.state === "pending");

  if (pull.state === "merged") return status("merged", "purple", "Merged", "");
  if (pull.state === "closed") return status("closed", "red", "Closed", "This pull request was closed without merging.");
  if (!pull.canWrite) return status("lock", "gray", "Merge is blocked", "You do not have push access to this repository.");
  if (pull.mergeable === "conflicting" || pull.mergeState === "dirty")
    return status("cross", "red", "Merge conflicts", "Resolve the merge conflicts before this can merge.");
  if (pull.isDraft) return status("draft", "gray", "This is still a draft", "Mark it ready for review before merging.");
  if (pull.reviewDecision === "changes_requested")
    return status("cross", "red", "Changes requested", "A reviewer asked for changes before this can merge.");
  if (pull.reviewDecision === "review_required")
    return status("clock", "amber", "Approval required", "Request another review before this can merge.");
  if (pull.mergeState === "blocked") return status("lock", "gray", "Merge is blocked", "Branch protection rules are not met yet.");
  if (pull.mergeState === "behind") return status("clock", "amber", "Branch is out of date", "Update it with the base branch first.");
  if (pull.mergeable === "unknown") return status("clock", "amber", "Checking mergeability", "GitHub is still working it out.");
  if (failing) return status("check", "gray", "Able to merge", "Some non-required checks are failing.", true);
  if (running) return status("check", "gray", "Able to merge", "Some checks are still running.", true);
  return status("check", "green", "Able to merge", pull.checks.length ? "All checks have passed." : "No conflicts with the base branch.", true);
}
