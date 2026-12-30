import { splitLocation } from "../../lib/split-location";
import { splitExplain } from "../../lib/explain-hunk";
import { onUserScroll, scrollBehavior } from "../../lib/scroll";
import { HunkExplain } from "./HunkExplain";
import { IconChevronDown } from "../../ui/icons";
import { useEffect, useMemo, useRef, useState } from "react";
import type { LayerFile } from "../../types";
import { unresolvedCount, useReview } from "../../lib/feedback";
import { navigate, useRoute } from "../../router";
import { routeToHash } from "../../types";
import { setUi, useUi } from "../../store";
import { Chip } from "../../ui/kit";
import {
  IconArrowUpRight,
  IconChevronLeft,
  IconChevronRight,
  IconPanel,
  IconX,
} from "../../ui/icons";
import { scrollToCanvasLine } from "../../components/canvas/DiffCanvas";
import { WarningIcon } from "./LayerExplanation";
import {
  hunkLocation,
  hunkOrdinal,
  pickHunkKey,
  stepHunkKey,
  type HunkEntry,
} from "./review-hunks-model";
import { useLayerHunkEntries } from "./use-layer-hunks";
import { HunkQuestions } from "./HunkQuestions";
import { useHunkQuestions } from "../../lib/hunk-questions";
import { QuestionBlock, RichText } from "./blocks";

type RailTab = "hunks" | "comments";

function isNarrowViewport(): boolean {
  return (
    typeof window !== "undefined" &&
    typeof window.matchMedia === "function" &&
    window.matchMedia("(max-width: 1023px)").matches
  );
}

function jumpToEntry(entry: HunkEntry) {
  const jumped = scrollToCanvasLine(entry.filePath, (entry.changed ?? entry).start, "center");
  if (!jumped) {
    const hit = Array.from(
      document.querySelectorAll<HTMLElement>("[data-kbd-file]"),
    ).find((el) => el.dataset.kbdFile === entry.filePath);
    hit?.scrollIntoView({ block: "start", behavior: scrollBehavior() });
  }
}

// ---------- hunk explanation card ----------

function HunkRiskBlock({ entry }: { entry: HunkEntry }) {
  // With no concrete risk there is nothing for a person to decide.
  if (!entry.risks.length) return null;
  return (
    <div className="mt-2 flex flex-col gap-1 border-t border-[#57432a]/60 pt-1.5">
      {entry.risks.map((risk, i) => (
        <details key={`${risk.refId ?? risk.kind}-${i}`} open className="group">
          <summary className="focus-ring flex min-h-8 cursor-pointer list-none items-start gap-1.5 rounded py-1 text-xs [&::-webkit-details-marker]:hidden">
            <span className="mt-0.5 shrink-0 text-[#ffce80]"><WarningIcon size={13} /></span>
            <span className="min-w-0 flex-1 font-semibold leading-4 text-txt-hi">
              <span className="sr-only">Needs human review, {risk.severity}: </span>
              {risk.title || "Needs human review"}
            </span>
            <IconChevronDown size={11} className="mt-0.5 shrink-0 -rotate-90 text-txt-lo group-open:rotate-0" />
          </summary>
          {risk.detail ? <p className="pb-1 pl-5 text-xs leading-5 text-txt-mid">{risk.detail}</p> : null}
        </details>
      ))}
    </div>
  );
}

function HunkExplanationCard({
  entry,
  active,
  onJump,
  cardRef,
}: {
  entry: HunkEntry;
  active: boolean;
  onJump: () => void;
  cardRef: (el: HTMLElement | null) => void;
}) {
  const shown = entry.changed ?? entry;
  const loc = hunkLocation(entry.filePath, shown.start, shown.end);
  const [name, lines] = splitLocation(loc).file.split(/:(?=[^:]*$)/);
  const review = useReview();
  const { explain, asked } = splitExplain(useHunkQuestions(review.session?.id ?? null, entry.key).questions);
  // Active and idle cards share one box, so moving between hunks shifts nothing.
  return (
    <article
      ref={cardRef}
      data-lr-hunk-key={entry.key}
      aria-current={active ? "true" : undefined}
      className={`mb-1 rounded-lg border p-3 ${
        active ? "border-[#46566c] bg-[#20242c]" : "border-transparent hover:bg-ink-850"
      }`}
    >
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5">
        <button
          type="button"
          onClick={onJump}
          title={`Go to ${loc}`}
          className="focus-ring inline-flex min-h-11 min-w-0 items-baseline gap-1.5 rounded text-left font-mono hover:underline sm:min-h-0"
        >
          <span className="min-w-0 truncate text-[13px] font-semibold text-txt-hi">{name}</span>
          {lines ? <span className="shrink-0 text-xs text-[#add4ff]">{lines}</span> : null}
        </button>
        <span className="flex-1" />
        {!entry.title && !entry.body && entry.source === "session" ? (
          <HunkExplain hunkID={entry.key} filePath={entry.filePath} question={explain} />
        ) : null}
      </div>
      {entry.title ? (
        <h3 className="mt-1 text-sm font-medium leading-snug text-txt-hi">
          <button
            type="button"
            onClick={onJump}
            className="focus-ring block w-full rounded text-left hover:underline"
          >
            {entry.title}
          </button>
        </h3>
      ) : null}
      {entry.body ? (
        <p className="mt-1 text-sm leading-relaxed text-txt-mid">{entry.body}</p>
      ) : null}
      {!entry.title && !entry.body && entry.source !== "session" ? (
        <p className="mt-1 text-xs leading-5 text-txt-lo">No explanation yet</p>
      ) : null}
      {entry.needsHumanReview ? <HunkRiskBlock entry={entry} /> : null}
      {asked.length ? (
        <div className="mt-2 flex flex-col gap-2">
          {asked.map((q) => (
            <QuestionBlock key={q.id} question={q} filePath={entry.filePath} variant="panel" />
          ))}
        </div>
      ) : null}
    </article>
  );
}

// ---------- right-hand hunk explanations rail ----------

export default function SummariesRail({
  files,
  layerId,
  activeHunk,
  activeHunkKey,
  onSelectHunk,
}: {
  files: LayerFile[];
  /** Scope session hunks to this layer; omitted in the all-files view. */
  layerId?: number;
  activeHunk?: HunkEntry | null;
  /** Controlled active hunk (LayerPage scroll-sync); falls back locally. */
  activeHunkKey?: string | null;
  onSelectHunk?: (entry: HunkEntry) => void;
}) {
  const { summariesRailOpen } = useUi();
  const [tab, setTab] = useState<RailTab>("hunks");
  const [ownActive, setOwnActive] = useState<string | null>(null);
  const review = useReview();
  const route = useRoute();
  const listRef = useRef<HTMLDivElement | null>(null);
  const pinned = useRef(false);
  const cardRefs = useRef(new Map<string, HTMLElement>());

  const entries = useLayerHunkEntries(layerId, files);

  const wantedKey =
    activeHunkKey !== undefined ? activeHunkKey : ownActive;
  const activeEntry = useMemo(
    () => activeHunk ?? entries.find((e) => e.key === wantedKey) ?? entries[0] ?? null,
    [activeHunk, entries, wantedKey],
  );
  const activeKey = activeEntry?.key ?? null;

  // Keep the active explanation card in view when the diff scrolls or the
  // prev/next controls move through hunks.
  useEffect(() => {
    if (tab !== "hunks" || !activeKey || !listRef.current) return;
    const container = listRef.current;
    const el = cardRefs.current.get(activeKey);
    if (!el) return;
    const cRect = container.getBoundingClientRect();
    const eRect = el.getBoundingClientRect();
    const top = eRect.top - cRect.top + container.scrollTop;
    const pad = 12;
    if (
      top < container.scrollTop + pad ||
      top + eRect.height > container.scrollTop + container.clientHeight - pad
    ) {
      container.scrollTo({
        top: Math.max(0, top - pad - Math.max(0, (container.clientHeight - eRect.height) / 2)),
        behavior: scrollBehavior(),
      });
    }
  }, [tab, activeKey, entries.length]);

  // Uncontrolled usage (the all-files view) still scroll-syncs the rail:
  // the hunk whose row sits at the scroll viewport's center becomes active.
  useEffect(() => {
    if (activeHunkKey !== undefined || onSelectHunk || tab !== "hunks") return;
    if (entries.length === 0) return;
    const host =
      document.querySelector<HTMLElement>("[data-lr-files-scroll]") ??
      document.querySelector<HTMLElement>(".cs-content-plane");
    if (!host) return;
    let raf = 0;
    const measure = () => {
      raf = 0;
      if (pinned.current) return;
      const hostRect = host.getBoundingClientRect();
      const probe = hostRect.top + hostRect.height / 2;
      const rows = host.querySelectorAll<HTMLElement>("[data-kbd-file][data-kbd-line]");
      let file: string | null = null;
      let line = 0;
      let fallback: HTMLElement | null = null;
      let bestDistance = Infinity;
      let found = false;
      rows.forEach((row) => {
        const rect = row.getBoundingClientRect();
        if (rect.bottom <= hostRect.top || rect.top >= hostRect.bottom) return;
        if (rect.top <= probe && rect.bottom > probe) {
          file = row.dataset.kbdFile ?? null;
          line = Number(row.dataset.kbdLine ?? 0);
          found = true;
        } else if (!found) {
          const dist = Math.abs(rect.top - probe);
          if (dist < bestDistance) {
            bestDistance = dist;
            fallback = row;
          }
        }
      });
      if (!file && fallback) {
        const f = fallback as HTMLElement | null;
        file = f?.dataset.kbdFile ?? null;
        line = Number(f?.dataset.kbdLine ?? 0);
      }
      if (!file) return;
      const key = pickHunkKey(entries, file, line);
      if (key) setOwnActive((prev) => (prev === key ? prev : key));
    };
    const onScroll = () => {
      if (!raf) raf = requestAnimationFrame(measure);
    };
    host.addEventListener("scroll", onScroll, { passive: true });
    const unpin = onUserScroll(host, () => (pinned.current = false));
    measure();
    return () => {
      unpin();
      host.removeEventListener("scroll", onScroll);
      if (raf) cancelAnimationFrame(raf);
    };
  }, [activeHunkKey, onSelectHunk, tab, entries]);

  const feedback = review.feedback;
  const unresolved = unresolvedCount(feedback);

  const select = (entry: HunkEntry, closeOverlayOnMobile: boolean) => {
    if (onSelectHunk) {
      onSelectHunk(entry);
    } else {
      pinned.current = true;
      setOwnActive(entry.key);
      jumpToEntry(entry);
    }
    if (closeOverlayOnMobile && isNarrowViewport()) {
      setUi({ summariesRailOpen: false });
    }
  };

  const step = (delta: 1 | -1) => {
    if (!entries.length) return;
    const nextKey = stepHunkKey(entries, activeKey, delta);
    const next = entries.find((e) => e.key === nextKey);
    if (next) select(next, false);
  };

  const goToComment = (filePath: string) => {
    navigate(routeToHash({ name: "files", file: filePath, projectID: route.projectID }));
  };

  if (!summariesRailOpen) {
    return (
      <div className="flex h-full w-10 shrink-0 flex-col items-center border-l border-ink-700 bg-[#0d0d0f] py-2">
        <button
          type="button"
          aria-label="Open hunk explanations"
          title="Open hunk explanations"
          onClick={() => setUi({ summariesRailOpen: true })}
          className="focus-ring inline-flex h-11 w-11 items-center justify-center rounded-md border border-transparent text-txt-lo transition-colors hover:bg-ink-700 hover:text-txt-hi lg:h-8 lg:w-8"
        >
          <IconPanel size={15} />
        </button>
      </div>
    );
  }

  const tabClass = (active: boolean) =>
    `focus-ring flex min-h-11 min-w-0 items-center gap-1 rounded-md px-1.5 text-sm transition-colors sm:min-h-8 ${
      active
        ? "font-semibold text-txt-hi"
        : "text-txt-lo hover:bg-ink-700 hover:text-txt-mid"
    }`;

  return (
    <>
      <button
        type="button"
        aria-label="Close hunk explanations"
        onClick={() => setUi({ summariesRailOpen: false })}
        className="absolute inset-0 z-30 cursor-default bg-black/55 lg:hidden"
      />
      <aside
        aria-label="Hunk explanations"
        className="absolute inset-y-0 right-0 z-40 flex h-full w-[min(22rem,calc(100vw-1.5rem))] shrink-0 flex-col border-l border-ink-700 bg-[#0d0d0f] shadow-pop lg:static lg:z-auto lg:w-[340px] lg:shadow-none"
      >
        <div className="flex flex-wrap items-center gap-1 border-b border-ink-700 px-2 py-2">
          <div
            role="tablist"
            aria-label="Review sidebar"
            className="flex min-w-[8rem] flex-1 items-center gap-0.5"
          >
            <button
              type="button"
              role="tab"
              aria-selected={tab === "hunks"}
              className={tabClass(tab === "hunks")}
              onClick={() => setTab("hunks")}
            >
              <span className="truncate">Hunks</span>
              <span className="font-mono text-xs tabular-nums text-txt-lo">
                {entries.length}
              </span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={tab === "comments"}
              className={tabClass(tab === "comments")}
              onClick={() => setTab("comments")}
            >
              <span className="truncate">Comments</span>
              <span className="font-mono text-xs tabular-nums text-txt-lo">
                {feedback.length}
              </span>
            </button>
          </div>
          {tab === "hunks" && entries.length > 0 ? (
            <div className="flex shrink-0 items-center">
              <button
                type="button"
                aria-label="Previous hunk"
                title="Previous hunk"
                onClick={() => step(-1)}
                className="focus-ring inline-flex h-11 w-9 items-center justify-center rounded-md text-txt-lo transition-colors hover:bg-ink-700 hover:text-txt-hi sm:h-8 sm:w-7"
              >
                <IconChevronLeft size={15} />
              </button>
              <span
                aria-live="polite"
                className="min-w-[2.75rem] text-center font-mono text-xs tabular-nums text-txt-lo"
              >
                {hunkOrdinal(entries, activeKey)} of {entries.length}
              </span>
              <button
                type="button"
                aria-label="Next hunk"
                title="Next hunk"
                onClick={() => step(1)}
                className="focus-ring inline-flex h-11 w-9 items-center justify-center rounded-md text-txt-lo transition-colors hover:bg-ink-700 hover:text-txt-hi sm:h-8 sm:w-7"
              >
                <IconChevronRight size={15} />
              </button>
            </div>
          ) : null}
          <button
            type="button"
            aria-label="Collapse hunk explanations"
            title="Collapse hunk explanations"
            onClick={() => setUi({ summariesRailOpen: false })}
            className="focus-ring inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-txt-lo transition-colors hover:bg-ink-700 hover:text-txt-hi sm:h-8 sm:w-8"
          >
            <IconX size={16} />
          </button>
        </div>

        {tab === "hunks" ? (
          <div
            ref={listRef}
            className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden overscroll-contain px-3 pb-5 pt-3 [overflow-wrap:anywhere]"
          >
            {entries.length === 0 ? (
              <div className="px-1 py-8 text-center text-xs text-txt-faint">
                No hunk explanations yet — they land with the describe pass.
              </div>
            ) : (
              entries.map((entry) => (
                <HunkExplanationCard
                  key={entry.key}
                  entry={entry}
                  active={entry.key === activeKey}
                  onJump={() => select(entry, true)}
                  cardRef={(el) => {
                    if (el) cardRefs.current.set(entry.key, el);
                    else cardRefs.current.delete(entry.key);
                  }}
                />
              ))
            )}
          </div>
        ) : (
          <div className="min-h-0 flex-1 space-y-1.5 overflow-y-auto overflow-x-hidden overscroll-contain px-3 pb-5 pt-3 [overflow-wrap:anywhere]">
            <div className="flex items-center gap-1.5 px-1 text-2xs text-txt-faint">
              <span>
                {unresolved} unresolved · {feedback.length} total
              </span>
            </div>
            {feedback.length === 0 ? (
              <div className="px-1 py-8 text-center text-xs text-txt-faint">
                No comments yet — click a diff line to add one.
              </div>
            ) : (
              feedback.map((f) => (
                <div
                  key={f.id}
                  className="rounded-md border border-ink-700 bg-[#131316] px-2.5 py-2"
                >
                  <button
                    type="button"
                    onClick={() => goToComment(f.filePath)}
                    title={`Open ${f.filePath} in the files view`}
                    className="focus-ring flex min-h-11 w-full items-center rounded text-left font-mono text-2xs text-[#add4ff] hover:underline sm:min-h-0"
                  >
                    <span className="truncate">
                      {f.filePath} · L{f.startLine}
                      {f.endLine > f.startLine ? `–${f.endLine}` : ""}
                    </span>
                  </button>
                  <RichText text={f.body} ctx={f} />
                  <div className="mt-1.5">
                    {f.resolved ? (
                      <Chip tone="green">Resolved ✓</Chip>
                    ) : (
                      <Chip tone="orange">Unresolved</Chip>
                    )}
                  </div>
                </div>
              ))
            )}
          </div>
        )}

        {/* The box stays here so selecting a hunk never resizes its card; the
            question and answer show on the card. */}
        {tab === "hunks" && activeEntry?.source === "session" ? (
          <div className="max-h-[55%] shrink-0 overflow-y-auto overscroll-contain border-t border-ink-700 p-3 [overflow-wrap:anywhere] lg:pb-14">
            <p className="mb-2 truncate font-mono text-xs text-txt-lo" title={activeEntry.filePath}>
              Ask about {splitLocation(hunkLocation(activeEntry.filePath, (activeEntry.changed ?? activeEntry).start, (activeEntry.changed ?? activeEntry).end)).file}
            </p>
            <HunkQuestions key={activeEntry.key} hunkID={activeEntry.key} filePath={activeEntry.filePath} variant="panel" questions={[]} />
          </div>
        ) : null}
      </aside>
    </>
  );
}
