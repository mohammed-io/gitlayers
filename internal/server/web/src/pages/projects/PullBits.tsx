import type { SVGProps } from "react";
import { IconGitMerge, IconGitPr } from "../../ui/icons";
import { initials, pullState } from "./github-browser-model";

type IconProps = SVGProps<SVGSVGElement> & { size?: number };

function base(p: IconProps) {
  const { size = 16, ...rest } = p;
  return {
    width: size,
    height: size,
    viewBox: "0 0 24 24",
    fill: "none",
    stroke: "currentColor",
    strokeWidth: 2,
    strokeLinecap: "round" as const,
    strokeLinejoin: "round" as const,
    "aria-hidden": true,
    ...rest,
  };
}

function ClosedIcon(p: IconProps) {
  return (
    <svg {...base(p)}>
      <circle cx="12" cy="12" r="9" />
      <path d="m9 9 6 6M15 9l-6 6" />
    </svg>
  );
}

export function PullStateIcon({
  state,
  draft,
  merged,
  size = 14,
}: {
  state?: string;
  draft?: boolean;
  merged?: boolean;
  size?: number;
}) {
  const kind = pullState({ state, draft, merged }).kind;
  if (kind === "merged") return <IconGitMerge size={size} aria-hidden="true" />;
  if (kind === "closed") return <ClosedIcon size={size} />;
  if (kind === "draft") return <IconGitPr size={size} aria-hidden="true" opacity={0.65} />;
  return <IconGitPr size={size} aria-hidden="true" />;
}

const STATE_COLOR: Record<string, string> = {
  open: "text-acc-green",
  draft: "text-txt-mid",
  merged: "text-purple-300",
  closed: "text-crit",
};

export function PullStateBadge({
  state,
  draft,
  merged,
  className = "",
}: {
  state?: string;
  draft?: boolean;
  merged?: boolean;
  className?: string;
}) {
  const info = pullState({ state, draft, merged });
  return (
    <span
      className={`inline-flex shrink-0 items-center gap-1 text-xs font-medium ${
        STATE_COLOR[info.kind] ?? "text-txt-mid"
      } ${className}`}
    >
      <PullStateIcon state={state} draft={draft} merged={merged} size={13} />
      {info.label}
    </span>
  );
}

export function BranchFlow({
  head,
  base,
  className = "",
}: {
  head?: string;
  base?: string;
  className?: string;
}) {
  if (!head && !base) return null;
  return (
    <span
      title={`Head branch ${head || "?"} into base branch ${base || "?"}`}
      className={`inline-flex min-w-0 items-center gap-1 font-mono text-2xs text-txt-lo ${className}`}
    >
      <span className="max-w-[12rem] truncate text-txt-mid">{head || "?"}</span>
      <span aria-hidden="true">→</span>
      <span className="max-w-[10rem] truncate">{base || "?"}</span>
    </span>
  );
}
