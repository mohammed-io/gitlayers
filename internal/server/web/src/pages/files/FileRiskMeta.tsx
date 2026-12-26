import type { PlannedFile, RiskBucket } from "./reviewPlan";

export const BUCKET_LABEL: Record<RiskBucket, string> = {
  high: "High attention",
  medium: "Medium attention",
  low: "Low attention",
  mechanical: "Mechanical",
};

const BUCKET_TONE: Record<RiskBucket, string> = {
  high: "text-major",
  medium: "text-txt-mid",
  low: "text-txt-lo",
  mechanical: "text-txt-lo",
};

/** Slim context strip above a file card: why it sits where it does. */
export default function FileRiskMeta({ planned }: { planned: PlannedFile }) {
  const reasons = planned.mechanical
    ? [planned.mechanical.label]
    : planned.risk.reasons;
  return (
    <div
      data-lr-risk={planned.bucket}
      className="flex flex-wrap items-center gap-x-1.5 gap-y-0.5 px-1 text-2xs"
    >
      <span className={`font-semibold ${BUCKET_TONE[planned.bucket]}`}>
        {BUCKET_LABEL[planned.bucket]}
      </span>
      <span className="text-txt-faint" aria-hidden>
        ·
      </span>
      <span className="min-w-0 text-txt-lo">{reasons.join(" · ")}</span>
      {planned.findingCount > 0 ? (
        <span className="ml-auto shrink-0 font-mono tabular-nums text-txt-lo">
          {planned.findingCount}{" "}
          {planned.findingCount === 1 ? "finding" : "findings"}
        </span>
      ) : null}
    </div>
  );
}
