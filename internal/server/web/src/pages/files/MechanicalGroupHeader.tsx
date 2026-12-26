import { IconChevronDown } from "../../ui/icons";
import type { MechanicalGroup } from "./reviewPlan";

/**
 * Collapsed home for repetitive/mechanical files. Expansion is always an
 * explicit click; nothing inside is marked reviewed automatically.
 */
export default function MechanicalGroupHeader({
  group,
  open,
  onToggle,
}: {
  group: MechanicalGroup;
  open: boolean;
  onToggle: () => void;
}) {
  const breakdown = group.breakdown
    .map((b) => `${b.count} ${b.label.toLowerCase()}`)
    .join(" · ");
  return (
    <div className="rounded-lg border border-ink-700 bg-[#131316] px-3 py-2.5">
      <div className="flex flex-col gap-2 md:flex-row md:items-center md:gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <h2 className="text-sm font-semibold text-txt-hi">
              Mechanical changes
            </h2>
            <span className="font-mono text-2xs tabular-nums text-txt-lo">
              {group.count} {group.count === 1 ? "file" : "files"}
            </span>
            <span className="font-mono text-2xs tabular-nums">
              {group.added > 0 ? (
                <span className="text-acc-green">+{group.added}</span>
              ) : null}
              {group.added > 0 && group.deleted > 0 ? (
                <span className="text-txt-faint"> </span>
              ) : null}
              {group.deleted > 0 ? (
                <span className="text-crit">−{group.deleted}</span>
              ) : null}
            </span>
          </div>
          <p className="mt-1 text-xs leading-relaxed text-txt-lo">{breakdown}</p>
          <p className="mt-0.5 text-2xs leading-relaxed text-txt-faint">
            Grouped by path and content heuristics. Nothing is marked reviewed
            automatically — expand to inspect each file.
          </p>
        </div>
        <button
          type="button"
          onClick={onToggle}
          aria-expanded={open}
          aria-controls="files-mechanical-files"
          className="focus-ring flex h-11 shrink-0 items-center justify-center gap-1.5 rounded-md border border-ink-500 px-3 text-xs font-medium text-txt-hi transition-colors hover:bg-ink-800 md:h-8"
        >
          <IconChevronDown
            size={14}
            className={`transition-transform ${open ? "rotate-180" : ""}`}
          />
          {open
            ? `Hide ${group.count} ${group.count === 1 ? "file" : "files"}`
            : `Show ${group.count} mechanical ${group.count === 1 ? "file" : "files"}`}
        </button>
      </div>
    </div>
  );
}
