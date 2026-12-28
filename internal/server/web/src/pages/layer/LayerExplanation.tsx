import { useStack } from "../../lib/api";
import { scrollToCanvasLine } from "../../components/canvas/DiffCanvas";
import type { ReactNode } from "react";
import { IconFlask } from "../../ui/icons";
import type { Layer } from "../../types";
import { layerLineCounts } from "../../components/shell-model";
import { IconArrowUpRight, IconChevronDown, IconChevronUp } from "../../ui/icons";
import {
  hunkLocation,
  type HunkEntry,
} from "./review-hunks-model";

export function WarningIcon({ size = 14 }: { size?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 18 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className="shrink-0"
    >
      <path d="M9 1.5 17 14.5H1L9 1.5Z" />
      <path d="M9 5.5v4.5" />
      <path d="M9 12.2v.3" />
    </svg>
  );
}

function ItemList({ items }: { items: { key: string; where: string; title: string; question?: string; open: () => void }[] }) {
  return (
    <ul className="mt-1.5 flex flex-col gap-2">
      {items.map((item) => (
        <li key={item.key} className="flex min-w-0 flex-col items-start">
          <span className="text-sm leading-snug text-txt-hi">{item.question ?? item.title}</span>
          <button type="button" onClick={item.open} title={`Go to ${item.where}`} className="focus-ring inline-flex min-h-11 max-w-full items-center gap-1 rounded font-mono text-xs text-[#add4ff] hover:underline sm:min-h-0">
            <span className="truncate">{item.where}</span>
            <IconArrowUpRight size={12} aria-hidden="true" className="shrink-0" />
          </button>
        </li>
      ))}
    </ul>
  );
}

export function LayerExplanation({
  layer,
  entries,
  expanded,
  onToggle,
  onOpenHunk,
  showHumanReview = true,
  actions,
}: {
  layer: Layer;
  /** Review controls, shown above everything else about the layer. */
  actions?: ReactNode;
  entries: HunkEntry[];
  expanded: boolean;
  onToggle: () => void;
  onOpenHunk: (entry: HunkEntry) => void;
  showHumanReview?: boolean;
}) {
  const stack = useStack();
  const paths = new Set(layer.files.map((file) => file.path));
  const findings = (stack.status === "ready" ? stack.stack.findings : []).filter((f) => paths.has(f.file));
  const concerns = (stack.status === "ready" ? stack.stack.securityConcerns : []).filter((c) => c.files.some((f) => paths.has(f)));
  const openLine = (file: string, line: number) => {
    const entry = entries.find((e) => e.filePath === file && line >= e.start && line <= e.end);
    if (entry) onOpenHunk({ ...entry, start: line, end: line });
    else scrollToCanvasLine(file, line);
  };
  const items = [
    ...findings.map((f) => ({
      key: f.id,
      where: f.line > 0 ? `${f.file}:${f.line}` : f.file,
      title: f.title,
      question: f.question,
      severe: ["critical", "major"].includes(f.severity.toLowerCase()),
      open: () => openLine(f.file, f.line),
    })),
    // A security concern shows on every hunk of its file: open the one that
    // carries its question or its line, else the first.
    ...concerns.map((c) => {
      const shown = entries.filter((e) => e.risks.some((r) => r.refId === c.id));
      const entry =
        shown.find((e) => e.risks.some((r) => r.refId === c.id && r.question)) ??
        shown.find((e) => c.line !== undefined && e.filePath === c.files[0] && c.line >= e.start && c.line <= e.end) ??
        shown[0];
      const file = entry?.filePath ?? c.files.find((f) => paths.has(f)) ?? "";
      return {
        key: c.id,
        where: entry ? hunkLocation(entry.filePath, entry.start, entry.end) : file,
        title: c.title,
        question: c.question,
        severe: true,
        open: () => (entry ? onOpenHunk(entry) : openLine(file, 1)),
      };
    }),
  ];
  const questions = items.filter((item) => item.question);
  const defects = items.filter((item) => !item.question && item.severe);
  const description = layer.description?.trim() ?? "";
  const counts = layerLineCounts(layer);
  const hasTestLines = counts.testAdded > 0 || counts.testDeleted > 0;
  const panelId = `layer-explanation-${layer.id}`;
  return (
    <div className="px-3 py-2 sm:px-4">
      {actions ? <div className="mb-1.5">{actions}</div> : null}
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <h1 className="text-lg font-bold leading-tight text-txt-hi sm:text-[22px]">
              {layer.title}
            </h1>
            <span className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 font-mono text-xs tabular-nums">
              <span
                title={`Product changes (test lines excluded): +${counts.productAdded} added, −${counts.productDeleted} removed`}
              >
                <span className="sr-only">Product changes: </span>
                <span className="text-[#7ee2a8]">+{counts.productAdded}</span>{" "}
                <span className="text-[#f1998f]">−{counts.productDeleted}</span>
              </span>
              {hasTestLines ? (
                <span
                  className="inline-flex items-center gap-1.5 rounded-md border border-ink-600 px-1.5"
                  title={`Test changes: +${counts.testAdded} added, −${counts.testDeleted} removed`}
                >
                  <span className="text-txt-lo"><IconFlask size={12} /></span>
                  <span className="sr-only">Test changes: </span>
                  <span>
                    <span className="text-[#7ee2a8]">+{counts.testAdded}</span>{" "}
                    <span className="text-[#f1998f]">−{counts.testDeleted}</span>
                  </span>
                </span>
              ) : null}
              {hasTestLines ? (
                <span className="text-txt-lo" title="All changes, tests included">
                  <span className="sr-only">Total: </span>(
                  <span className="text-[#7ee2a8]">+{counts.productAdded + counts.testAdded}</span>{" "}
                  <span className="text-[#f1998f]">−{counts.productDeleted + counts.testDeleted}</span>)
                </span>
              ) : null}
            </span>
          </div>
        </div>
        <button
          type="button"
          onClick={onToggle}
          aria-expanded={expanded}
          aria-controls={panelId}
          className="focus-ring flex min-h-11 shrink-0 items-center gap-1 rounded-md px-2 text-xs text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi sm:min-h-8"
        >
          {expanded ? "Collapse" : "Expand"}
          {expanded ? (
            <IconChevronUp size={14} aria-hidden="true" />
          ) : (
            <IconChevronDown size={14} aria-hidden="true" />
          )}
        </button>
      </div>

      {expanded ? (
        <div id={panelId} className="mt-1.5 sm:mt-2">
          {description ? (
            <p className="max-w-[900px] text-sm leading-relaxed text-txt-mid sm:text-[15px]">
              {description}
            </p>
          ) : null}

          {showHumanReview && questions.length > 0 ? (
            <section aria-label="Needs human review" className="mt-3 rounded-lg border border-[#57432a] bg-[#251f18] px-3 py-2.5 sm:px-4">
              <h2 className="inline-flex items-center gap-1.5 text-sm font-semibold text-[#ffce80]">
                <WarningIcon size={14} />
                Needs human review
              </h2>
              <ItemList items={questions} />
            </section>
          ) : null}
          {showHumanReview && defects.length > 0 ? (
            <section aria-label="AI findings" className="mt-3 rounded-lg border border-ink-700 px-3 py-2.5 sm:px-4">
              <h2 className="text-sm font-semibold text-txt-hi">AI findings</h2>
              <ItemList items={defects} />
            </section>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}

export default LayerExplanation;
