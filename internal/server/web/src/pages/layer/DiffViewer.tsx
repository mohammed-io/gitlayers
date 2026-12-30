import { isAllTest } from "../../lib/test-file";
import { scrollBehavior } from "../../lib/scroll";
import { changedRange } from "./review-hunks-model";
import { useCallback, useMemo, useRef, useState } from "react";
import type { HunkSummary, Layer, LayerFile, ReviewFinding } from "../../types";
import { parseUnifiedDiff } from "../files/parseDiff";
import { CanvasDiffView, scrollToCanvasLine } from "../../components/canvas/DiffCanvas";
import { buildCanvasRows } from "../../components/canvas/rows";
import { fileStateKey, toggleViewed, setFileCollapsed, useUi } from "../../store";
import { useStack } from "../../lib/api";
import { useProjectID } from "../../lib/query";
import { addComment, closeComposer, openComposer, resolveComment, sendToAgent, useReview } from "../../lib/feedback";
import { resetSeen, setSeen, summaryKey, useSeen } from "../../lib/seen";
import {
  IconArrowUpRight,
  IconCheckCircle,
  IconChevronDown,
  IconComment,
  IconCopy,
  IconFlask,
  IconEye,
  IconEyeOff,
  IconFile,
  IconRefresh,
} from "../../ui/icons";
import { Chip, IconBtn, ShortcutKbd } from "../../ui/kit";
import { CommentBlock, FindingBlock, severityTone, type CommentDisplay } from "./blocks";

// ---------- inline comment composer ----------

export function CommentComposer({
  filePath,
  anchorLine,
  endLine = anchorLine,
  fileLevel,
}: {
  filePath: string;
  anchorLine: number;
  endLine?: number;
  fileLevel: boolean;
}) {
  const [draft, setDraft] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const target = fileLevel ? "this file" : endLine > anchorLine ? `lines ${anchorLine}–${endLine}` : `line ${anchorLine}`;
  const save = async () => {
    if (!draft.trim() || saving) return;
    setSaving(true);
    setError(null);
    const ok = await addComment(draft);
    setSaving(false);
    if (!ok) setError("Save failed — is the letsreview server still running?");
  };
  return (
    <div className="mx-2 my-2 max-w-3xl overflow-hidden rounded-lg border border-ink-500 bg-ink-800 sm:ml-20 focus-within:border-[#cbb6ff]">
      <div className="flex items-center gap-2 px-3 pt-3">
        <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-[#cbb6ff] text-xs font-bold text-ink-950">
          Y
        </span>
        <span className="text-sm font-medium text-txt-hi">You</span>
        <span title={filePath} className="truncate text-xs text-[#cbb6ff]">
          {target}
        </span>
      </div>
      <textarea
        autoFocus
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => {
          if ((e.metaKey || e.ctrlKey) && e.key === "Enter") void save();
          if (e.key === "Escape") {
            e.preventDefault();
            e.stopPropagation();
            closeComposer();
          }
        }}
        rows={3}
        placeholder={`What should change on ${target}?`}
        aria-label={`Comment on ${target}`}
        className="block w-full resize-y bg-transparent px-3 py-3 text-base leading-relaxed text-txt-hi outline-none placeholder:text-txt-mid sm:text-sm"
      />
      {error ? <div className="px-3 pb-1 text-2xs text-crit">{error}</div> : null}
      <div className="flex gap-2 overflow-x-auto px-3 pb-2">
        {["Add tests", "Simplify", "Handle errors", "Explain why", "Check security", "Revert"].map(action =>
          <button key={action} className="focus-ring shrink-0 rounded-md border border-ink-500 px-2 py-2 text-xs text-txt-mid hover:text-txt-hi"
            onClick={() => setDraft(text => `${text}${text ? "\n" : ""}${action} for ${target}.`)}>{action}</button>)}
      </div>
      <div className="flex flex-row-reverse items-center gap-2 border-t border-ink-500 px-3 py-2">
        <button
          type="button"
          onClick={() => void save()}
          disabled={!draft.trim() || saving}
          className="focus-ring min-h-11 rounded-md bg-[#62dfaa] px-3 text-sm font-semibold text-ink-950 disabled:opacity-50 sm:min-h-9"
        >
          <span className="inline-flex items-center gap-2">
            {saving ? "Saving…" : "Save comment"}
            <ShortcutKbd id="composer.save" />
          </span>
        </button>
        <button
          type="button"
          onClick={closeComposer}
          className="focus-ring min-h-11 rounded-md px-3 text-sm text-txt-mid hover:bg-ink-700 sm:min-h-9"
        >
          <span className="inline-flex items-center gap-2">
            Cancel
            <ShortcutKbd id="composer.cancel" />
          </span>
        </button>
      </div>
      <div className="border-t border-acc-blue/10 bg-[#10161d] px-3 py-1 text-2xs text-txt-faint">
        Sent to the review agent when you submit the review
      </div>
    </div>
  );
}

// ---------- whitespace-only empty state ----------

function WhitespaceBody() {
  return (
    <div className="py-16 text-center">
      <IconFile size={32} className="mx-auto text-txt-faint" />
      <div className="mt-3 font-mono text-sm text-txt-hi">Whitespace changes only</div>
      <div className="mt-1 text-xs text-txt-lo">
        This file's only changes are whitespace, hidden by
        <br />
        your Hide whitespace setting.
      </div>
      <button
        type="button"
        className="mt-3 text-xs text-acc-orange underline underline-offset-2 hover:opacity-80"
      >
        Show whitespace
      </button>
    </div>
  );
}

// ---------- comment indexing ----------

export function toDisplay(f: {
  id: string;
  filePath: string;
  startLine: number;
  endLine: number;
  body: string;
  resolved: boolean;
  sentAt?: string;
}): CommentDisplay {
  return {
    id: f.id,
    filePath: f.filePath,
    startLine: f.startLine,
    endLine: f.endLine,
    body: f.body,
    resolved: f.resolved,
    sentAt: f.sentAt,
  };
}

// ---------- hunk summaries (layering-pass digests) ----------

const HUNK_SEV_TONE: Record<string, "red" | "orange" | "neutral"> = {
  high: "red",
  medium: "orange",
  low: "neutral",
};

type SevFilter = "all" | "high" | "medium" | "low";

/** First commentable range inside [start, end]: added lines win (new-file
 * numbers), else deleted lines (old-file numbers). Shared with the
 * summaries rail. */
export function commentTarget(
  sections: ReturnType<typeof parseUnifiedDiff>,
  start: number,
  end: number,
): { line: number; endLine: number; kind: "add" | "del" } | null {
  let addLo = 0;
  let addHi = 0;
  let delLo = 0;
  let delHi = 0;
  for (const sec of sections) {
    if (sec.type !== "rows") continue;
    for (const row of sec.rows) {
      if (row.type === "add" && row.newNo >= start && row.newNo <= end) {
        if (!addLo) addLo = row.newNo;
        addHi = row.newNo;
      } else if (row.type === "del" && row.oldNo >= start && row.oldNo <= end) {
        if (!delLo) delLo = row.oldNo;
        delHi = row.oldNo;
      }
    }
  }
  if (addLo) return { line: addLo, endLine: addHi, kind: "add" };
  if (delLo) return { line: delLo, endLine: delHi, kind: "del" };
  return null;
}

/** One digest card: range header, severity, seen toggle, go-to-line,
 * comment shortcut, collapsible body. Shared by the inline file-card list
 * and the summaries rail; seen state lives in the shared store so both
 * agree. Collapse state stays with the caller. */
export function SummaryItem({
  file,
  sections,
  summary,
  index,
  canComment,
  collapsed,
  onToggleCollapse,
}: {
  file: LayerFile;
  sections: ReturnType<typeof parseUnifiedDiff>;
  summary: HunkSummary;
  index: number;
  canComment: boolean;
  collapsed: boolean;
  onToggleCollapse: () => void;
}) {
  const seen = useSeen();
  const key = summaryKey(useProjectID() ?? "", file.path, index);
  const isSeen = !!seen[key];
  const s = summary;
  const shown = changedRange([file], file.path, s.start, s.end);
  const target = commentTarget(sections, s.start, s.end);
  const commentHere = () => {
    if (target)
      openComposer(file.path, target.line, false, target.kind, target.endLine);
  };
  return (
    <div
      className={`mb-1.5 rounded-md border bg-[#131316] px-2.5 py-2 transition-colors ${
        isSeen ? "border-ink-700 opacity-70" : "border-ink-600"
      }`}
    >
      <div className="flex items-center gap-1.5">
        <button
          type="button"
          onClick={onToggleCollapse}
          aria-expanded={!collapsed}
          aria-label={collapsed ? "Expand summary" : "Collapse summary"}
          className="flex min-w-0 flex-1 items-center gap-1.5 text-left"
        >
          <IconChevronDown
            size={12}
            className={`shrink-0 text-txt-faint transition-transform ${collapsed ? "-rotate-90" : ""}`}
          />
          <span className="shrink-0 rounded bg-ink-700 px-1.5 py-px font-mono text-2xs font-normal tabular-nums text-txt-mid">
            {shown.start === shown.end ? `${shown.start}` : `${shown.start}–${shown.end}`}
          </span>
          <Chip tone={HUNK_SEV_TONE[s.severity] ?? "neutral"}>
            {s.severity}
          </Chip>
        </button>
        <span className="ml-auto flex shrink-0 gap-0.5">
          <IconBtn
            label={isSeen ? "Mark as unseen" : "Mark as seen"}
            onClick={() => setSeen(key, !isSeen)}
          >
            {isSeen ? <IconEyeOff size={13} /> : <IconEye size={13} />}
          </IconBtn>
          <IconBtn
            label={`Go to line ${shown.start}`}
            onClick={() => scrollToCanvasLine(file.path, shown.start)}
          >
            <IconArrowUpRight size={13} />
          </IconBtn>
          {canComment && target ? (
            <IconBtn label="Comment on this range" onClick={commentHere}>
              <IconComment size={13} />
            </IconBtn>
          ) : null}
        </span>
      </div>
      {collapsed ? null : (
        <div className="mt-1.5">
          <p className="text-[13px] leading-relaxed text-txt-mid">{s.text}</p>
          {canComment && target ? (
            <div className="mt-1.5 flex justify-end gap-1.5">
              <button
                type="button"
                onClick={commentHere}
                className="focus-ring flex h-7 items-center gap-1.5 rounded-md border border-ink-600 px-2 text-xs text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi"
              >
                <IconComment size={12} />
                Comment
              </button>
            </div>
          ) : null}
        </div>
      )}
    </div>
  );
}

function HunkSummaryList({
  file,
  sections,
  canComment,
}: {
  file: LayerFile;
  sections: ReturnType<typeof parseUnifiedDiff>;
  canComment: boolean;
}) {
  const [filter, setFilter] = useState<SevFilter>("all");
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const all = file.hunkSummaries ?? [];
  const seen = useSeen();
  const projectID = useProjectID() ?? "";
  const keyOf = (i: number) => summaryKey(projectID, file.path, i);
  const counts = useMemo(() => {
    const c: Record<string, number> = { high: 0, medium: 0, low: 0 };
    for (const s of all) c[s.severity] = (c[s.severity] ?? 0) + 1;
    return c;
  }, [all]);
  const seenCount = useMemo(
    () => all.filter((_, i) => seen[keyOf(i)]).length,
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [all, seen],
  );
  const shown =
    filter === "all"
      ? all.map((s, i) => ({ s, i }))
      : all
          .map((s, i) => ({ s, i }))
          .filter(({ s }) => s.severity === filter);
  const pills: Array<{ key: SevFilter; label: string }> = [
    { key: "all", label: `All ${all.length}` },
    ...(counts.high ? [{ key: "high" as const, label: `High ${counts.high}` }] : []),
    ...(counts.medium
      ? [{ key: "medium" as const, label: `Medium ${counts.medium}` }]
      : []),
    ...(counts.low ? [{ key: "low" as const, label: `Low ${counts.low}` }] : []),
  ];
  const toggleCollapse = (key: string) =>
    setCollapsed((prev) => ({ ...prev, [key]: !prev[key] }));
  const anyCollapsed = Object.values(collapsed).some(Boolean);
  const collapseAll = (value: boolean) =>
    setCollapsed(Object.fromEntries(all.map((_, i) => [keyOf(i), value])));
  return (
    <div className="border-b border-ink-700 bg-[#101014]">
      <div className="flex items-center gap-1.5 px-3 pb-1 pt-2">
        <span className="text-2xs font-semibold uppercase tracking-wide text-txt-faint">
          Summaries
        </span>
        {pills.map((p) => (
          <button
            key={p.key}
            type="button"
            onClick={() => setFilter(p.key)}
            aria-pressed={filter === p.key}
            className={`rounded-full border px-2 py-px text-2xs transition-colors ${
              filter === p.key
                ? "border-acc-blue/50 bg-acc-blue/10 text-txt-hi"
                : "border-ink-600 text-txt-lo hover:text-txt-mid"
            }`}
          >
            {p.label}
          </button>
        ))}
        <span
          className="ml-auto flex items-center gap-1.5 text-2xs text-txt-faint"
          title={`${seenCount} of ${all.length} summaries seen`}
        >
          <span className="font-mono tabular-nums">
            {seenCount}/{all.length}
          </span>
          <IconBtn
            label="Reset seen progress"
            onClick={() => resetSeen(all.map((_, i) => keyOf(i)))}
          >
            <IconRefresh size={12} />
          </IconBtn>
          <IconBtn
            label={anyCollapsed ? "Expand all" : "Collapse all"}
            onClick={() => collapseAll(!anyCollapsed)}
          >
            <IconChevronDown
              size={12}
              className={`transition-transform ${anyCollapsed ? "" : "rotate-180"}`}
            />
          </IconBtn>
        </span>
      </div>
      <div className="max-h-96 overflow-y-auto px-3 pb-2">
        {shown.map(({ s, i }) => {
          const key = keyOf(i);
          return (
            <SummaryItem
              key={key}
              file={file}
              sections={sections}
              summary={s}
              index={i}
              canComment={canComment}
              collapsed={!!collapsed[key]}
              onToggleCollapse={() => toggleCollapse(key)}
            />
          );
        })}
      </div>
    </div>
  );
}

// ---------- file card ----------

export function FileCard({
  file,
  target,
  index,
}: {
  file: LayerFile;
  target: boolean;
  index: number;
}) {
  // Collapse lives in the shared store so the keyboard (h/l) can fold the
  // cursor's file from anywhere in the diff view.
  const projectID = useProjectID() ?? "";
  const stateKey = fileStateKey(projectID, file.path);
  const collapsed = useUi().collapsedFiles[stateKey] === true;
  const [showSums, setShowSums] = useState(false);
  const viewed = useUi().viewedFiles[stateKey] === true;
  const didScroll = useRef(false);
  const review = useReview();

  const canComment = review.status === "ready";
  const composer = review.composer;
  const composerHere = composer?.filePath === file.path;

  // Auto-scroll to the routed file card — inside a ref callback (no effects).
  const cardRef = useCallback(
    (el: HTMLDivElement | null) => {
      if (!el) {
        didScroll.current = false;
        return;
      }
      if (target && !didScroll.current) {
        didScroll.current = true;
        el.scrollIntoView({ block: "start", behavior: scrollBehavior() });
      }
    },
    [target],
  );

  // Feedback for this file, indexed by line. Line numbers follow the server's
  // convention: comments on added lines anchor to new numbers, deletions to
  // old numbers; startLine 0 means the whole file.
  const fileComments = useMemo(
    () => review.feedback.filter((f) => f.filePath === file.path).map(toDisplay),
    [review.feedback, file.path],
  );
  const byNew = useMemo(() => {
    const map = new Map<number, CommentDisplay[]>();
    for (const c of fileComments) {
      if (c.startLine === 0) continue;
      const line = Math.max(c.startLine, c.endLine);
      map.set(line, [...(map.get(line) ?? []), c]);
    }
    return map;
  }, [fileComments]);

  const onCommentLine = (kind: "add" | "del", line: number, endLine = line) => {
    if (!canComment) return;
    openComposer(file.path, line, false, kind, endLine);
  };

  const resolve = (id: string) => void resolveComment(id);

  const send = (id: string) => void sendToAgent([id]);

  // Pipeline findings for this file, anchored at their reported line. They
  // render inline under the diff line, mirroring reviewer comments.
  const stackEntry = useStack();
  const fileFindings = useMemo(
    () =>
      stackEntry.status === "ready"
        ? stackEntry.stack.findings.filter((f) => f.file === file.path)
        : [],
    [stackEntry, file.path],
  );
  const findingsByLine = useMemo(() => {
    const map = new Map<number, ReviewFinding[]>();
    for (const f of fileFindings) {
      if (!f.line) continue; // line 0 → file-level finding
      map.set(f.line, [...(map.get(f.line) ?? []), f]);
    }
    return map;
  }, [fileFindings]);

  // Line numbers presentable under a rendered row. Findings whose line is
  // collapsed or truncated render once at the top of the card. Visible
  // context lines can anchor findings just like added lines.
  // Both parents own a single bulk query. A binary or metadata-only change
  // legitimately has no text rows and must never start a per-file request.
  const sections = useMemo(() => parseUnifiedDiff(file.diff), [file.diff]);
  const claimable = useMemo(() => {
    const set = new Set<number>();
    for (const sec of sections) {
      if (sec.type !== "rows") continue;
      for (const row of sec.rows) {
        if (row.type === "add" || row.type === "ctx") set.add(row.newNo);
        else if (row.type === "del") set.add(row.oldNo);
      }
    }
    return set;
  }, [sections]);
  const unanchoredFindings = useMemo(
    () => fileFindings.filter((f) => f.line === 0 || !claimable.has(f.line)),
    [fileFindings, claimable],
  );

  // Flat row model for the canvas renderer — one slot per changed/context
  // line or collapsed bar; numbering comes straight from parseUnifiedDiff.
  // Split mode (QALAMIO-51) pairs dels with adds for side-by-side columns.
  const ui = useUi();
  const canvasRows = useMemo(
    () => buildCanvasRows(sections, ui.diffView),
    [sections, ui.diffView],
  );

  // Line comments anchor to new-file line numbers when possible (the server's
  // line convention); deleted lines only claim a number when no added line
  // shares it, so one number never paints two panes.
  const addNewNos = useMemo(() => {
    const set = new Set<number>();
    for (const sec of sections) {
      if (sec.type !== "rows") continue;
      for (const row of sec.rows) {
        if (row.type === "add" || row.type === "ctx") set.add(row.newNo);
      }
    }
    return set;
  }, [sections]);

  // Line-comment/finding/composer panels are pinned under their anchor rows
  // inside CanvasDiffView; the canvas paints rows, DOM carries interactivity.
  const lineComposer =
    composerHere && composer && !composer.fileLevel && composer.line !== 0
      ? {
          kind: composer.kind === "del" ? ("del" as const) : ("add" as const),
          line: composer.line,
          endLine: composer.endLine,
          node: <CommentComposer key={`${composer.line}:${composer.endLine}`} filePath={file.path} anchorLine={composer.line} endLine={composer.endLine} fileLevel={false} />,
        }
      : null;

  const slash = file.path.lastIndexOf("/");
  const dir = slash === -1 ? "" : file.path.slice(0, slash + 1);
  const base = slash === -1 ? file.path : file.path.slice(slash + 1);

  const RANK: Record<string, number> = { critical: 0, major: 1, minor: 2, trivial: 3 };
  const maxSeverity = fileFindings.reduce(
    (acc, f) => ((RANK[f.severity] ?? 9) < (RANK[acc] ?? 9) ? f.severity : acc),
    "trivial",
  );

  return (
    <div
      ref={cardRef}
      data-lr-file-index={index}
      className="scroll-mt-[68px] overflow-visible rounded-lg border border-ink-700 bg-[#131316]"
    >
      {/* header */}
      <div className="flex min-h-11 flex-wrap items-center gap-x-2 border-b border-ink-700 bg-ink-850 px-2 sm:px-3">
        <button
          type="button"
          aria-label="Toggle file"
          aria-expanded={!collapsed}
          className="focus-ring flex h-11 w-11 shrink-0 items-center justify-center rounded text-txt-mid hover:bg-ink-700 hover:text-txt-hi sm:w-6"
          onClick={() => setFileCollapsed(projectID, file.path, !collapsed)}
        >
          <IconChevronDown
            size={14}
            className={`transition-transform ${collapsed ? "-rotate-90" : ""}`}
          />
        </button>
        <span
          className="flex min-w-0 flex-[1_1_10rem] items-baseline font-mono text-xs sm:text-sm"
          title={file.summary ? `${file.path} — ${file.summary}` : file.path}
        >
          {dir && <span className="min-w-0 truncate text-txt-mid">{dir}</span>}
          <span className="max-w-full shrink-0 truncate font-semibold text-txt-hi">{base}</span>
        </span>
        {isAllTest(file) ? (
          <span title="Test file: every changed line is a test" className="shrink-0 text-[#cbb6ff]">
            <IconFlask size={13} />
            <span className="sr-only">Test file</span>
          </span>
        ) : null}
        <IconBtn
          label="Copy path"
          onClick={() => {
            void navigator.clipboard?.writeText(file.path);
          }}
        >
          <IconCopy size={13} />
        </IconBtn>

        <div className="ml-auto flex max-w-full flex-wrap items-center justify-end gap-2 text-xs tabular-nums">
          {fileFindings.length > 0 ? (
            <Chip tone={severityTone(maxSeverity).chip}>
              {fileFindings.length} {fileFindings.length === 1 ? "finding" : "findings"}
            </Chip>
          ) : null}
          {(file.hunkSummaries?.length ?? 0) > 0 ? (
            <button
              type="button"
              onClick={() => setShowSums((v) => !v)}
              title="Per-hunk change summaries from the layering pass"
              className={`flex h-7 items-center gap-1.5 rounded-md border px-2 text-xs transition-colors ${
                showSums
                  ? "border-acc-blue/40 bg-acc-blue/10 text-txt-hi"
                  : "border-ink-600 text-txt-mid hover:bg-ink-700"
              }`}
            >
              Summaries {file.hunkSummaries!.length}
            </button>
          ) : null}
          {file.added > 0 && <span className="text-[#62dfaa]">+{file.added}</span>}
          {file.deleted > 0 && <span className="text-[#ff9797]">−{file.deleted}</span>}
          <IconBtn
            label="Add file comment"
            onClick={() => {
              if (canComment) openComposer(file.path, 0, true, "file");
            }}
          >
            <IconComment size={14} />
          </IconBtn>
          <button
            type="button"
            onClick={() => toggleViewed(projectID, file.path)}
            aria-pressed={viewed}
            className={`focus-ring flex min-h-11 items-center gap-1.5 rounded-md border px-2 text-xs transition-colors sm:min-h-8 ${
              viewed
                ? "border-acc-green/40 bg-acc-greenDim text-acc-green"
                : "border-ink-600 text-txt-mid hover:bg-ink-700"
            }`}
          >
            <IconCheckCircle size={13} />
            {viewed ? "Viewed" : "Mark viewed"}
          </button>
        </div>
      </div>

      {/* body */}
      {!collapsed &&
        (file.whitespaceOnly ? (
          <WhitespaceBody />
        ) : !sections.length ? (
          <div className="px-3 py-6 text-center text-sm text-txt-mid">
            {file.binary ? "Binary file" : "No text diff available"}
          </div>
        ) : (
          <div>
            {/* per-hunk change summaries from the layering pass */}
            {showSums && (file.hunkSummaries?.length ?? 0) > 0 ? (
              <HunkSummaryList
                file={file}
                sections={sections}
                canComment={canComment}
              />
            ) : null}
            {/* file-level comments and the file-level composer */}
            {composerHere && composer?.fileLevel ? (
              <CommentComposer filePath={file.path} anchorLine={0} fileLevel />
            ) : null}
            {fileComments
              .filter((c) => c.startLine === 0)
              .map((c) => (
                <CommentBlock key={c.id} comment={c} onResolve={resolve} onSend={send} />
              ))}
            {/* findings whose line is not a rendered change (context,
                collapsed, or truncated) render once at the top */}
            {unanchoredFindings.map((f) => (
              <FindingBlock key={f.id} finding={f} showLine={f.line !== 0} />
            ))}
            <CanvasDiffView
              filePath={file.path}
              sections={sections}
              rows={canvasRows}
              commentsByLine={byNew}
              findingsByLine={findingsByLine}
              addNewNos={addNewNos}
              canComment={canComment}
              onCommentLine={onCommentLine}
              onResolve={resolve}
              onSend={send}
              composer={lineComposer}
            />
          </div>
        ))}
    </div>
  );
}

// ---------- files view ----------

export function FilesView({ layer, fileIndex }: { layer: Layer; fileIndex?: number }) {
  return (
    <div className="flex min-w-0 flex-col gap-3 px-1 pb-[30dvh] sm:px-4 md:pb-[40dvh]">
      {layer.files.map((f, i) => (
        <FileCard key={`${f.path}-${i}`} file={f} target={fileIndex === i} index={i} />
      ))}
    </div>
  );
}
