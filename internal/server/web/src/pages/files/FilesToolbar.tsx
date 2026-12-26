import { useMemo } from "react";
import { DiffViewToggle } from "../../components/DiffViewToggle";
import {
  IconChevronLeft,
  IconChevronRight,
  IconPanel,
  IconSearch,
  IconX,
} from "../../ui/icons";
import { BUCKET_LABEL } from "./FileRiskMeta";
import type { PlannedFile, RiskBucket, RiskFilter, RiskCounts } from "./reviewPlan";

const FILTERS: Array<{ key: RiskFilter; label: string; title: string }> = [
  { key: "all", label: "All", title: "All files" },
  { key: "high", label: "High", title: "High attention files" },
  { key: "medium", label: "Medium", title: "Medium attention files" },
  { key: "low", label: "Low", title: "Low attention files" },
  { key: "mechanical", label: "Mechanical", title: "Mechanical changes" },
];

const BUCKET_ORDER: RiskBucket[] = ["high", "medium", "low", "mechanical"];

const navBtn =
  "focus-ring flex h-11 w-11 shrink-0 items-center justify-center rounded-md border border-ink-600 text-txt-lo transition-colors hover:bg-ink-800 hover:text-txt-hi disabled:pointer-events-none disabled:opacity-40 md:h-7 md:w-7";

function groupedOptions(
  files: PlannedFile[],
): Array<{ bucket: RiskBucket; files: PlannedFile[] }> {
  return BUCKET_ORDER.map((bucket) => ({
    bucket,
    files: files.filter((p) => p.bucket === bucket),
  })).filter((g) => g.files.length > 0);
}

export default function FilesToolbar({
  query,
  onQuery,
  risk,
  onRisk,
  counts,
  navFiles,
  activePath,
  onJump,
  onPrev,
  onNext,
  isNarrow,
  onOpenSummaries,
}: {
  query: string;
  onQuery: (value: string) => void;
  risk: RiskFilter;
  onRisk: (value: RiskFilter) => void;
  counts: RiskCounts;
  navFiles: PlannedFile[];
  activePath: string | null;
  onJump: (path: string) => void;
  onPrev: () => void;
  onNext: () => void;
  isNarrow: boolean;
  onOpenSummaries: () => void;
}) {
  const groups = useMemo(() => groupedOptions(navFiles), [navFiles]);
  const activeIndex = activePath
    ? navFiles.findIndex((p) => p.file.path === activePath)
    : -1;
  const canPrev = activeIndex > 0;
  const canNext = activeIndex >= 0 && activeIndex < navFiles.length - 1;

  return (
    <div className="flex shrink-0 flex-col gap-2 border-b border-ink-700 bg-[#0d0d0f] px-3 py-2 md:px-4">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-0 flex-1 basis-48">
          <IconSearch
            size={14}
            className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-txt-faint"
          />
          <input
            type="search"
            value={query}
            onChange={(e) => onQuery(e.target.value)}
            placeholder="Filter files by path…"
            aria-label="Filter files by path"
            className="focus-ring h-11 w-full rounded-md border border-ink-600 bg-ink-900 pl-8 pr-11 text-base text-txt-hi outline-none placeholder:text-txt-faint focus:border-ink-500 md:h-8 md:pr-9 md:text-xs"
          />
          {query ? (
            <button
              type="button"
              aria-label="Clear file filter"
              onClick={() => onQuery("")}
              className="focus-ring absolute right-0 top-0 flex h-11 w-11 items-center justify-center rounded-md text-txt-lo hover:text-txt-hi md:h-8 md:w-8"
            >
              <IconX size={13} />
            </button>
          ) : null}
        </div>
        <div className="flex items-center gap-1">
          {isNarrow ? (
            <button
              type="button"
              onClick={onOpenSummaries}
              className="focus-ring flex h-11 items-center gap-1.5 rounded-md border border-ink-600 px-3 text-sm text-txt-mid hover:bg-ink-800"
            >
              <IconPanel size={15} />
              Summaries
            </button>
          ) : null}
          <DiffViewToggle />
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-x-2 gap-y-2">
        <div
          role="group"
          aria-label="Filter by risk"
          className="flex min-w-0 max-w-full items-center gap-1 overflow-x-auto pb-0.5"
        >
          {FILTERS.map((f) => (
            <button
              key={f.key}
              type="button"
              onClick={() => onRisk(f.key)}
              aria-pressed={risk === f.key}
              title={f.title}
              className={`focus-ring flex h-11 shrink-0 items-center gap-1.5 rounded-md border px-2.5 text-xs transition-colors md:h-7 ${
                risk === f.key
                  ? "border-ink-500 bg-ink-700 text-txt-hi"
                  : "border-ink-700 text-txt-lo hover:bg-ink-850 hover:text-txt-mid"
              }`}
            >
              <span>{f.label}</span>
              <span className="font-mono text-2xs tabular-nums text-txt-faint">
                {counts[f.key]}
              </span>
            </button>
          ))}
        </div>

        <div className="flex w-full min-w-0 items-center gap-1 sm:ml-auto sm:w-auto">
          <button
            type="button"
            aria-label="Previous file"
            disabled={!canPrev}
            onClick={onPrev}
            className={navBtn}
          >
            <IconChevronLeft size={15} />
          </button>
          <select
            aria-label="Jump to file"
            value={activePath ?? ""}
            disabled={navFiles.length === 0}
            onChange={(e) => {
              if (e.target.value) onJump(e.target.value);
            }}
            className="focus-ring h-11 min-w-0 flex-1 rounded-md border border-ink-600 bg-ink-900 px-2 font-mono text-base text-txt-mid outline-none disabled:opacity-40 sm:max-w-[280px] md:h-7 md:text-xs"
          >
            {navFiles.length === 0 ? <option value="">No files</option> : null}
            {groups.map((g) => (
              <optgroup key={g.bucket} label={BUCKET_LABEL[g.bucket]}>
                {g.files.map((p) => (
                  <option key={p.file.path} value={p.file.path}>
                    {p.file.path}
                  </option>
                ))}
              </optgroup>
            ))}
          </select>
          <button
            type="button"
            aria-label="Next file"
            disabled={!canNext}
            onClick={onNext}
            className={navBtn}
          >
            <IconChevronRight size={15} />
          </button>
        </div>
      </div>

      <p className="text-2xs leading-relaxed text-txt-faint">
        Risk-first order uses heuristic signals, not a review verdict. Files are
        never marked reviewed automatically.
      </p>
    </div>
  );
}
