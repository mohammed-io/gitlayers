import { appLocation } from "../../lib/location";
import {
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
  type RefObject,
} from "react";
import { useQuery } from "@tanstack/react-query";
import { routeToHash, type Layer, type ReviewFinding } from "../../types";
import { navigate } from "../../router";
import { useStack } from "../../lib/api";
import { CanvasDiffView } from "../../components/canvas/DiffCanvas";
import { buildCanvasRows } from "../../components/canvas/rows";
import { ShortcutKbd, control, quietControl } from "../../ui/kit";
import { addComment, closeComposer, openComposer, resolveComment, sendToAgent, useReview, useSessionStaleness } from "../../lib/feedback";
import { keys, queryClient, useProjectID } from "../../lib/query";
import { hunkQueryKey, useHunks } from "../../lib/hunk-questions";
import { parseUnifiedDiff } from "../files/parseDiff";
import { CommentComposer, toDisplay } from "./DiffViewer";
import { WarningIcon } from "./LayerExplanation";
import { HunkQuestions } from "./HunkQuestions";
import type { CommentDisplay } from "./blocks";
import { cardsFor, explainCard, gesture, hunkWindow, matchCards, resumeQueue, reviewPosition, type ReviewCard } from "./deck";

const action = "focus-ring flex min-h-11 items-center justify-center rounded-lg px-3 text-sm font-medium hover:bg-ink-600 disabled:opacity-40";
type Decision = "approved" | "rejected" | "skipped";
type CardContext = ReturnType<typeof explainCard>;
type MatchedCard = ReturnType<typeof matchCards>[number];
const NO_FINDINGS = new Map<number, ReviewFinding[]>();

function HunkCanvas({
  card,
  canComment,
  commentsByLine,
  composer,
  onCommentLine,
  onResolve,
  onSend,
}: {
  card: ReviewCard;
  canComment: boolean;
  commentsByLine: Map<number, CommentDisplay[]>;
  composer: {
    kind: "add" | "del";
    line: number;
    endLine?: number;
    node: ReactNode;
  } | null;
  onCommentLine: (kind: "add" | "del", line: number, endLine?: number) => void;
  onResolve: (id: string) => void;
  onSend: (id: string) => void;
}) {
  const projectID = useProjectID();
  const wideQuery = useQuery({
    queryKey: projectID
      ? (["swipe-context", projectID, card.path] as const)
      : (["swipe-context", "none"] as const),
    enabled: !!projectID,
    staleTime: Infinity,
    queryFn: async (): Promise<string | null> => {
      const encoded = card.path.split("/").map(encodeURIComponent).join("/");
      const res = await fetch(
        `/api/projects/${projectID}/change-stack/files/${encoded}?context=24`,
      );
      if (!res.ok) return null;
      const json = (await res.json()) as { file?: { diff?: string } };
      return json.file?.diff ?? null;
    },
  });
  const windowed = useMemo(
    () => hunkWindow(card, wideQuery.data ?? null),
    [card, wideQuery.data],
  );
  const sections = useMemo(
    () => parseUnifiedDiff(windowed.diff).filter((section) => section.type !== "collapsed"),
    [windowed.diff],
  );
  const rows = useMemo(() => buildCanvasRows(sections), [sections]);
  const addNewNos = useMemo(() => {
    const set = new Set<number>();
    for (const section of sections) {
      if (section.type !== "rows") continue;
      for (const row of section.rows) {
        if (row.type === "add" || row.type === "ctx") set.add(row.newNo);
      }
    }
    return set;
  }, [sections]);
  return <CanvasDiffView filePath={card.path} sections={sections} rows={rows}
    commentsByLine={commentsByLine} findingsByLine={NO_FINDINGS} addNewNos={addNewNos}
    canComment={canComment} onCommentLine={onCommentLine} onResolve={onResolve} onSend={onSend}
    composer={composer} cardRows={windowed.cardRows} />;
}

function ExplanationBar({
  card, open, onToggle, buttonRef, panelId,
}: {
  card: MatchedCard;
  open: boolean;
  onToggle: () => void;
  buttonRef: RefObject<HTMLButtonElement | null>;
  panelId: string;
}) {
  const text = card.stored?.explanation || card.summary?.text || "No explanation yet.";
  const risks = card.stored?.risks ?? [];
  return (
    <button
      ref={buttonRef}
      type="button"
      aria-expanded={open}
      aria-haspopup="dialog"
      aria-controls={panelId}
      onClick={onToggle}
      className="focus-ring flex h-11 shrink-0 items-center gap-2 border-t border-ink-600 bg-ink-900 px-3 text-left"
    >
      <span className="min-w-0 flex-1 truncate text-sm text-txt-mid">{text}</span>
      {card.stored?.requiresAttention && (
        <span className="shrink-0 text-xs font-semibold text-[#efbd6b]">Needs human review</span>
      )}
      {risks.length > 0 && (
        <span className="shrink-0 rounded border border-[#efbd6b]/40 bg-[#efbd6b]/10 px-1.5 text-2xs tabular-nums text-[#efbd6b]">
          {risks.length} {risks.length === 1 ? "risk" : "risks"}
        </span>
      )}
      <span aria-hidden="true" className="shrink-0 text-txt-mid">{open ? "⌄" : "⌃"}</span>
    </button>
  );
}

function ExplanationPanel({
  card, context, questions, panelId, titleId, panelRef, onClose, onKeyDown,
}: {
  card: MatchedCard;
  context: CardContext;
  questions?: ReactNode;
  panelId: string;
  titleId: string;
  panelRef: RefObject<HTMLDivElement | null>;
  onClose: () => void;
  onKeyDown: (event: ReactKeyboardEvent<HTMLDivElement>) => void;
}) {
  const text = card.stored?.explanation || card.summary?.text || "No explanation yet.";
  const risks = card.stored?.risks ?? [];
  return (
    <div className="absolute inset-0 z-30">
      <div
        aria-hidden="true"
        className="absolute inset-0 bg-ink-950/70"
        onPointerDown={(event) => {
          event.preventDefault();
          onClose();
        }}
      />
      <div
        ref={panelRef}
        id={panelId}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        onKeyDown={onKeyDown}
        className="focus-ring absolute inset-x-2 bottom-2 top-2 flex flex-col overflow-hidden rounded-lg border border-ink-500 bg-ink-900 shadow-2xl sm:inset-x-4"
      >
        <div className="flex shrink-0 items-center gap-2 border-b border-ink-600 px-4 py-3">
          <h2 id={titleId} className="min-w-0 flex-1 text-sm font-semibold text-txt-hi">AI explanation</h2>
          <button
            type="button"
            onClick={onClose}
            className="focus-ring min-h-11 rounded-md px-3 text-sm text-txt-mid hover:bg-ink-700 hover:text-txt-hi sm:min-h-8"
          >
            Close
          </button>
        </div>
        <div className="min-h-0 flex-1 space-y-3 overflow-y-auto overscroll-contain px-4 py-4">
          {card.stored?.requiresAttention && (
            <strong className="block text-sm text-[#efbd6b]">Needs human review</strong>
          )}
          <p className="max-w-prose text-base font-medium leading-6 text-txt-hi">{text}</p>
          {!risks.length && context.checks.length > 0 && (
            <p className="max-w-prose text-sm leading-5 text-[#efbd6b]">{context.checks[0]}</p>
          )}
          {risks.map((risk, i) => (
            <p key={i} className="max-w-prose text-sm leading-5 text-[#efbd6b]">
              {risk.title} {risk.detail}
            </p>
          ))}
          {questions && (
            <div className="border-t border-ink-600 pt-3">{questions}</div>
          )}
        </div>
      </div>
    </div>
  );
}

export function SwipeReview({ layer }: {layer: Layer}) {
  const project = useProjectID();
  const {session,status,composer} = useReview();
  const {stale,staleness} = useSessionStaleness(session?.id ?? null);
  const [refreshing,setRefreshing] = useState(false);
  const [refreshError,setRefreshError] = useState("");
  async function refresh() {
    if (!project || refreshing || composer) return;
    setRefreshing(true);
    try {
      if (staleness === "diff_changed") {
        const response = await fetch(`/api/projects/${project}/sessions`, {
          method:"POST", headers:{"Content-Type":"application/json"}, body:JSON.stringify({mode:"stack"}),
        });
        if (!response.ok) throw new Error();
      }
      await queryClient.invalidateQueries({queryKey:keys.sessions(project)});
      await queryClient.invalidateQueries({queryKey:keys.layer(project,layer.id)});
      setRefreshError("");
    } catch {
      setRefreshError("Refresh failed. Try again.");
    } finally {
      setRefreshing(false);
    }
  }
  const endpoint = project && session ? `/api/projects/${project}/sessions/${session.id}/hunks` : "";
  const query = useHunks(session?.id ?? null);
  const raw = useMemo(() => cardsFor(layer.files),[layer.files]);
  const cards = useMemo(() => matchCards(raw,query.hunks),[raw,query.hunks]);
  const pending = cards.filter(c => !c.stored?.decision);
  const [queue,setQueue] = useState<ReturnType<typeof resumeQueue> | null>(null);
  const loading = status === "loading" || (!!endpoint && query.status === "loading");
  const [startNext,setStartNext] = useState(() => new URLSearchParams(appLocation().split("?")[1]).has("swipe"));
  useEffect(() => {
    if (!startNext || loading || stale || !cards.length) return;
    setStartNext(false);
    setQueue(pending.length ? resumeQueue(cards) : {cards,history:[]});
    window.history.replaceState(null,"",location.href.replace(/([?&])swipe=1$/, ""));
  },[startNext,loading,stale,cards,pending]);
  return <div className={`ml-auto flex flex-wrap items-center justify-end gap-2 ${stale ? "shrink-0" : "w-full justify-between sm:w-auto sm:justify-end"}`}>
    {stale ? refreshError && <span role="alert" className="text-xs text-crit">{refreshError}</span> :
      <span className="text-xs tabular-nums text-txt-mid" title={`Hunks reviewed: ${cards.length-pending.length} of ${cards.length}`}>{loading ? "Loading review…" : query.status === "error" ? "Progress unavailable" : `${cards.length-pending.length}/${cards.length} reviewed`}</span>}
    {stale ? <button type="button" title={composer ? "Finish your draft first" : "The code changed since this review began"} className={quietControl} disabled={refreshing || !!composer} onClick={refresh}>{refreshing ? "Refreshing…" : "Review latest"}</button> :
    <div className="flex flex-wrap items-center gap-2">
      {pending.length < cards.length && pending.length > 0 && <button className={quietControl} onClick={() => setQueue(resumeQueue(cards))}>Continue review</button>}
      <button disabled={loading || cards.length === 0} className={`${control} border-[#62dfaa] bg-[#62dfaa] text-[#10281f] hover:bg-[#7ce8bc] sm:border-[#62dfaa]/50 sm:bg-transparent sm:text-[#62dfaa] sm:hover:bg-[#62dfaa]/10`} onClick={() => setQueue({cards,history:[]})}>
        {/* A card being flicked sideways. */}
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <rect x="8" y="4" width="8" height="14" rx="2" transform="rotate(8 12 11)" />
          <path d="M5 9l-3 3 3 3M19 9l3 3-3 3" />
        </svg>
        Swipe review
      </button>
    </div>}
    {queue && <Deck layer={layer} cards={queue.cards} initial={queue.history} endpoint={endpoint} stale={stale} exit={() => {
      setQueue(null);
      if (project && session) void queryClient.invalidateQueries({queryKey:hunkQueryKey(project,session.id)});
    }} />}
  </div>;
}

function Deck({layer, cards, initial, endpoint, stale, exit}: {layer: Layer; cards: ReturnType<typeof matchCards>; initial: Decision[]; endpoint:string; stale:boolean; exit: () => void}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const originalEndpoint = useRef(endpoint);
  const review = useReview();
  const stack = useStack();
  const projectID = useProjectID();
  const layers = stack.status === "ready" ? stack.stack.layers : [];
  const position = layers.findIndex(l=>l.id===layer.id);
  const next = position >= 0 ? layers[position+1] : undefined;
  const [expanded,setExpanded] = useState(false);
  const [history, setHistory] = useState<Decision[]>(initial);
  const [comment, setComment] = useState(false);
  const [rejecting, setRejecting] = useState(false);
  const [previous, setPrevious] = useState<number | null>(null);
  const [draft, setDraft] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [offset, setOffset] = useState(0);
  const [explainOpen, setExplainOpen] = useState(false);
  const explainPanelRef = useRef<HTMLDivElement>(null);
  const explainButtonRef = useRef<HTMLButtonElement>(null);
  const explainWasOpen = useRef(false);
  const explainPanelId = useId();
  const explainTitleId = useId();
  const drag = useRef<{x:number; y:number; id:number} | null>(null);
  const {index, browsing, canGoBack} = reviewPosition(history.length, previous);
  function visit(position: number | null) {
    if (busy || comment) return;
    reset();
    setError("");
    setPrevious(position === history.length ? null : position);
  }
  const card = cards[index];
  const cardPath = card?.path ?? "";
  const context = useMemo(() => card && explainCard(card),[card]);
  const composer = review.composer;
  const composerHere = !!card && composer?.filePath === card.path;
  const canComment = review.status === "ready";
  const fileComments = useMemo(
    () => review.feedback.filter(f => f.filePath === cardPath).map(toDisplay),
    [review.feedback, cardPath],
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
    if (!canComment || !card) return;
    openComposer(card.path, line, false, kind, endLine);
  };
  const resolve = (id: string) => void resolveComment(id);
  const send = (id: string) => void sendToAgent([id]);
  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    return () => el.close();
  }, []);
  // A composer or explanation panel belongs to the hunk it was opened on.
  useEffect(() => {
    closeComposer();
    setExplainOpen(false);
  }, [index, cardPath]);
  useEffect(() => {
    if (explainOpen) {
      explainWasOpen.current = true;
      explainPanelRef.current?.focus();
    } else if (explainWasOpen.current) {
      explainWasOpen.current = false;
      explainButtonRef.current?.focus();
    }
  }, [explainOpen]);
  useEffect(() => {
    if (!explainOpen) return;
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Node | null;
      if (!target) return;
      if (explainPanelRef.current?.contains(target)) return;
      if (explainButtonRef.current?.contains(target)) return;
      setExplainOpen(false);
    };
    document.addEventListener("pointerdown", onPointerDown, true);
    return () => document.removeEventListener("pointerdown", onPointerDown, true);
  }, [explainOpen]);
  const decide = async (value: Decision | "undo", reason?: string) => {
    const undo = value === "undo";
    const target = undo ? cards[index - 1] : card;
    if (!target || busy || browsing || explainOpen || (undo && index <= initial.length) || (comment && !rejecting)) return;
    setError("");
    if (value === "rejected" && reason === undefined) {
      setRejecting(true);
      setComment(true);
      return;
    }
    if (review.status !== "none" && (undo ? history[index-1] : value) !== "skipped") {
      if (stale || !target.stored || !endpoint || originalEndpoint.current !== endpoint) {
        setError("This change isn't in the current review session. Exit and start a fresh review.");
        return;
      }
      const decision = undo ? target.stored.decision?.decision : value === "approved" ? "approve" : "reject";
      setBusy(true);
      try {
        const response = await fetch(`${endpoint}/${target.stored.id}/decision`,{
          method:decision ? "PUT" : "DELETE",
          headers:{"Content-Type":"application/json"},
          body:decision ? JSON.stringify({decision,comment:reason || undefined}) : undefined,
        });
        if (!response.ok) throw new Error();
        if (reason && projectID && review.session) {
          void queryClient.invalidateQueries({queryKey:keys.feedback(projectID,review.session.id)});
        }
      } catch {
        setError("Decision not saved. Check the connection and try again.");
        return;
      } finally {
        setBusy(false);
      }
    }
    setComment(false);
    setRejecting(false);
    setDraft("");
    setHistory(undo ? history.slice(0,-1) : [...history,value]);
  };
  const cancel = () => {
    if (busy) return;
    if (composer) {
      closeComposer();
      return;
    }
    if (explainOpen) {
      setExplainOpen(false);
      return;
    }
    if (comment) {
      if (draft.trim() && !window.confirm("Discard this comment?")) return;
      setRejecting(false);
      setComment(false);
      setDraft("");
      setError("");
    } else exit();
  };
  const save = async () => {
    if (busy || !draft.trim()) return;
    if (rejecting) return decide("rejected",draft.trim());
    if (stale || originalEndpoint.current !== endpoint) {
      setError("The review changed. Copy your draft before returning to the latest changes.");
      return;
    }
    setBusy(true);
    try {
      openComposer(card.path,card.line,false,card.kind,card.endLine);
      if (!await addComment(draft)) throw new Error();
      setComment(false);
      setDraft("");
      setError("");
    } catch {
      closeComposer();
      setError("Couldn't save this comment. Check the review connection and retry.");
    } finally {
      setBusy(false);
    }
  };
  function reset() {
    drag.current = null;
    setOffset(0);
  }
  const lineComposer =
    composerHere && composer && !composer.fileLevel && composer.line !== 0 && !comment && card
      ? {
          kind: composer.kind === "del" ? ("del" as const) : ("add" as const),
          line: composer.line,
          endLine: composer.endLine,
          node: (
            <CommentComposer
              key={`${composer.line}:${composer.endLine}`}
              filePath={card.path}
              anchorLine={composer.line}
              endLine={composer.endLine}
              fileLevel={false}
            />
          ),
        }
      : null;
  const panelKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (event.key !== "Tab") return;
    const panel = explainPanelRef.current;
    if (!panel) return;
    const focusables = panel.querySelectorAll<HTMLElement>(
      'button:not([disabled]),a[href],textarea,input,select,[tabindex]:not([tabindex="-1"])',
    );
    if (focusables.length === 0) {
      event.preventDefault();
      panel.focus();
      return;
    }
    const first = focusables[0];
    const last = focusables[focusables.length - 1];
    const active = document.activeElement;
    if (event.shiftKey) {
      if (active === panel || active === first) {
        event.preventDefault();
        last.focus();
      }
    } else if (active === last) {
      event.preventDefault();
      first.focus();
    }
  };
  return <dialog ref={dialog} aria-label="Swipe review" onCancel={event => { event.preventDefault(); cancel(); }}
    onKeyDown={event => {
      event.stopPropagation();
      if (event.key === "Escape") {
        if (composer) {
          event.preventDefault();
          closeComposer();
          return;
        }
        if (explainOpen) {
          event.preventDefault();
          setExplainOpen(false);
          return;
        }
        return;
      }
      if (explainOpen || composer) return;
      if (event.repeat || comment || event.altKey || event.metaKey || event.ctrlKey ||
        (event.target as HTMLElement).closest("textarea,input,select,[contenteditable]")) return;
      // Arrows decide like a swipe. While looking back (nothing to decide),
      // or with Shift, they move through the hunks instead.
      const move = browsing || event.shiftKey;
      if (event.key === "ArrowLeft") {
        event.preventDefault();
        if (!move) decide("rejected");
        else if (canGoBack) visit(index-1);
      }
      if (event.key === "ArrowRight") {
        event.preventDefault();
        if (!move) decide("approved");
        else if (browsing) visit(index+1);
      }
      if (event.key === "a") decide("approved");
      if (event.key === "r") decide("rejected");
      if (event.key === "s") decide("skipped");
    }}
    className="fixed inset-0 m-0 h-[100dvh] max-h-none w-full max-w-none overflow-hidden bg-ink-950 text-txt-hi backdrop:bg-ink-950">
    <div className="mx-auto flex h-full max-w-5xl flex-col pt-[env(safe-area-inset-top)]">
      <header className="flex shrink-0 items-center gap-2 px-2 py-1">
        <button className={action} onClick={cancel}>{comment ? "Cancel" : "Exit"}</button>
        <button className="focus-ring flex min-h-11 min-w-0 flex-1 items-center justify-center gap-2 text-sm font-semibold" aria-expanded={expanded} onClick={()=>setExpanded(!expanded)}>
          <span className="truncate">{layer.title}</span><span aria-hidden="true">{expanded ? "⌃" : "⌄"}</span>
        </button>
        {canGoBack && !comment && <button className={`${action} !px-2`} disabled={busy} aria-label="Previous hunk" onClick={()=>visit(index-1)}>‹ Back<ShortcutKbd id="swipe.prev" className="ml-1.5" /></button>}
        <span className="pr-2 text-sm tabular-nums text-txt-mid" aria-live="polite">{Math.min(index+1,cards.length)} / {cards.length}</span>
      </header>
      {(layer.description || layer.check) && !comment && <div className={`shrink-0 overflow-y-auto overscroll-contain px-4 pb-3 text-sm leading-5 text-txt-mid ${expanded ? "max-h-[24dvh]" : "max-h-24"}`}>
        <p className={expanded ? "" : "line-clamp-2"}>{layer.description}</p>
        {layer.check && <p className={`mt-1 text-txt-hi ${expanded ? "" : "line-clamp-2"}`}><span className="mr-1.5 inline-flex align-[-2px] text-[#ffce80]"><WarningIcon size={14} /></span>{layer.check}</p>}
      </div>}
      <div className="flex h-1 shrink-0 gap-0.5 bg-ink-950" aria-label="Layer progress">
        {cards.length <= 60 ? cards.map((_,i) => <span key={i} className={`flex-1 ${history[i] === "approved" ? "bg-[#62dfaa]" : history[i] === "rejected" ? "bg-[#ff9797]" : history[i] === "skipped" ? "bg-txt-lo" : i === index ? "bg-acc-blue" : "bg-ink-500"}`}/>) :
          <div className="flex-1 bg-ink-600"><div className="h-full bg-[#62dfaa]" style={{width:`${100*index/cards.length}%`}}/></div>}
      </div>
      {card ? <>
        <div className="relative flex min-h-0 flex-1 flex-col">
          <section key={index} className="min-h-0 flex-1 overflow-y-auto overscroll-contain"
            style={{transform:`translateX(${offset}px)`,transition:offset || window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "none" : "transform 160ms ease-out"}}>
            <div className="break-words bg-ink-900 px-4 pb-3 pt-4">
              <div className="mb-1 flex items-baseline gap-2 text-xs tabular-nums">
                <span className="min-w-0 flex-1 break-all font-mono text-txt-mid">{card.path}:{card.line}{card.endLine > card.line && `–${card.endLine}`}</span>
                <span className="text-[#62dfaa]">+{card.added}</span><span className="text-[#ff9797]">−{card.deleted}</span>
              </div>
              {browsing && <p role="status" className={`mb-1 text-sm font-semibold ${history[index]==="approved" ? "text-[#62dfaa]" : history[index]==="rejected" ? "text-[#ff9797]" : "text-txt-mid"}`}>{history[index]==="approved" ? "Approved" : history[index]==="rejected" ? "Changes requested" : "Skipped"}</p>}
              {(!browsing || history[index]==="skipped") && card.stored?.decision && <div className="text-xs text-[#cbb6ff]">{card.stored.decision.decision === "approve" ? "Previously approved" : "Changes requested"}</div>}
            </div>
            <HunkCanvas card={card} canComment={canComment && !comment}
              commentsByLine={byNew} composer={lineComposer}
              onCommentLine={onCommentLine} onResolve={resolve} onSend={send} />
          </section>
          <ExplanationBar card={card} open={explainOpen} onToggle={() => setExplainOpen(v => !v)}
            buttonRef={explainButtonRef} panelId={explainPanelId} />
          {explainOpen && <ExplanationPanel card={card} context={context}
            questions={card.stored && !stale ? <HunkQuestions hunkID={card.stored.id} filePath={card.path}/> : null}
            panelId={explainPanelId}
            titleId={explainTitleId} panelRef={explainPanelRef} onClose={() => setExplainOpen(false)}
            onKeyDown={panelKeyDown} />}
        </div>
        {error && <p role="alert" className="px-4 text-sm text-crit">{error}</p>}
        <footer className="shrink-0 border-t border-ink-500 bg-ink-900 px-2 pb-[max(12px,env(safe-area-inset-bottom))]">
          {browsing ? <div className="flex items-center justify-between gap-2 pt-2">
            <button className={action} onClick={()=>visit(null)}>{history.length===cards.length ? "Back to summary" : "Resume review"}</button>
            <button className={`${action} border border-ink-500`} onClick={()=>visit(index+1)}>Next ›<ShortcutKbd id="swipe.next" className="ml-1.5" /></button>
          </div> : comment ? <div className="flex flex-col gap-2 p-2">
            {rejecting && <label htmlFor="swipe-reason" className="text-sm font-medium">What needs to change? Write a comment for the author.</label>}
            <textarea id="swipe-reason" autoFocus rows={2} aria-label="Hunk comment" placeholder="What should change here?" value={draft}
              className="focus-ring w-full rounded-md border border-ink-500 bg-ink-800 p-3 text-base"
              onChange={e => setDraft(e.target.value)} disabled={busy}/>
            {rejecting ? <div className="flex flex-wrap items-center justify-end gap-2">
              {!draft.trim() && <button className={`${action} text-txt-mid`} disabled={busy} onClick={()=>decide("rejected","")}>Reject without comment</button>}
              <button className={`${action} bg-[#ff9797] text-ink-950 hover:!bg-red-200`} disabled={!draft.trim() || busy} onClick={save}>Request changes</button>
            </div> : <button className={`${action} bg-[#62dfaa] text-ink-950 hover:!bg-emerald-300`} disabled={!draft.trim() || busy} onClick={save}>Save comment</button>}
          </div> : <>
            <div className="flex min-h-14 touch-none select-none items-center justify-center gap-3 text-sm text-txt-mid"
              onPointerDown={e => {
                if (!e.isPrimary || e.button !== 0) { reset(); return; }
                e.currentTarget.setPointerCapture(e.pointerId);
                drag.current = {x:e.clientX, y:e.clientY, id:e.pointerId};
              }}
              onPointerMove={e => {
                const start = drag.current;
                if (!start || start.id !== e.pointerId) return;
                const dx = e.clientX-start.x, dy=e.clientY-start.y;
                if (Math.abs(dy)>12 && Math.abs(dy)>Math.abs(dx)) return reset();
                setOffset(Math.max(-150,Math.min(150,dx)));
              }}
              onPointerUp={e => {
                const start = drag.current;
                reset();
                if (!start || start.id !== e.pointerId) return;
                const value = gesture(e.clientX-start.x,e.clientY-start.y,e.currentTarget.clientWidth);
                if (value) decide(value);
              }} onLostPointerCapture={reset} onPointerCancel={reset}>
              {offset > 24 ? <span className="text-[#62dfaa]">Approve →</span> : offset < -24 ? <span className="text-[#ff9797]">← Request changes</span> : "←   Swipe here to decide   →"}
            </div>
            <div className="flex items-center justify-evenly gap-1">
              <button className={action} disabled={index <= initial.length || busy} onClick={() => decide("undo")}>Undo</button>
              <button aria-label="Request changes" title="Request changes (R or ←)" className={`${action} relative h-14 w-14 rounded-full bg-red-400/15 !text-3xl text-[#ff9797]`} onClick={() => decide("rejected")}>×<ShortcutKbd id="swipe.reject" className="absolute left-1/2 top-full mt-1 -translate-x-1/2" /></button>
              <button className={`${action} !px-1`} disabled={review.status !== "ready" || !!review.composer} onClick={() => setComment(true)}>Comment</button>
              <button aria-label="Approve" title="Approve (A or →)" className={`${action} relative h-14 w-14 rounded-full bg-emerald-400/15 !text-2xl text-[#62dfaa]`} onClick={() => decide("approved")}>✓<ShortcutKbd id="swipe.approve" className="absolute left-1/2 top-full mt-1 -translate-x-1/2" /></button>
              <button className={`${action} inline-flex items-center gap-2`} onClick={() => decide("skipped")}>Skip<ShortcutKbd id="swipe.skip" /></button>
            </div>
          </>}
        </footer>
      </> : <div className="m-auto flex flex-col items-center gap-4 p-6">
        <h2 className="text-center text-xl font-semibold">{cards.length ? `End of ${layer.title}` : "No text changes to review"}</h2>
        <p className="text-sm text-txt-mid">{history.filter(d => d === "approved").length} approved · {history.filter(d => d === "rejected").length} need changes · {history.filter(d => d === "skipped").length} skipped</p>
        {error && <p role="alert" className="text-crit">{error}</p>}
        {index > 0 && <button className={action} onClick={() => decide("undo")}>Undo last decision</button>}
        {next && <div className="flex max-w-md flex-col gap-3 border-t border-ink-500 pt-5 text-center">
          <p className="text-sm text-txt-mid">Start the next layer?</p>
          <strong>{next.title}</strong>
          <p className="line-clamp-3 text-sm text-txt-mid">{next.description}</p>
          <button className={`${action} bg-[#62dfaa] text-ink-950 hover:!bg-emerald-300`} onClick={()=>{
            exit();
            navigate(`${routeToHash({name:"layer",layerId:next.id,projectID:projectID ?? undefined})}?swipe=1`);
          }}>Start next layer →</button>
        </div>}
        <button className={`${action} border border-ink-500`} onClick={exit}>Back to layer</button>
      </div>}
    </div>
  </dialog>;
}
