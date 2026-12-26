import type { LayerFile } from "../../types";
import type { HunkItem } from "../../lib/feedback-evidence";
import { detectSensitivity } from "../../components/canvas/sensitive.ts";

export function gesture(dx: number, dy: number, width: number) {
  if (Math.abs(dx) < Math.max(64, Math.min(132, width * .24)) ||
      Math.abs(dx) < Math.abs(dy) * 1.8) return null;
  return dx > 0 ? "approved" : "rejected";
}

export function cardsFor(files: LayerFile[]) {
  return files.flatMap(file => (file.diff || "").split(/(?=^@@ -\d+)/m).flatMap(diff => {
    const header = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,(\d+))? @@/.exec(diff);
    if (!header) return [];
    const start = Number(header[2]);
    const end = start + Math.max(0, Number(header[3] ?? 1) - 1);
    let old = Number(header[1]), next = start;
    let firstAdd = 0, firstDel = 0, lastAdd = 0, lastDel = 0, added = 0, deleted = 0;
    for (const row of diff.split("\n")) {
      if (row[0] === "+") { firstAdd ||= next; lastAdd = next++; added++; }
      if (row[0] === "-") { firstDel ||= old; lastDel = old++; deleted++; }
      if (row[0] === " ") { old++; next++; }
    }
    if (!firstAdd && !firstDel) return [];
    const summary = file.hunkSummaries?.find(s => s.start <= end && s.end >= start);
    return [{ path: file.path, diff, header:diff.split("\n",1)[0].trimEnd(), start, end, summary,
      line: firstAdd || firstDel, endLine: lastAdd || lastDel, added, deleted,
      kind: firstAdd ? "add" as const : "del" as const }];
  }));
}

export type ReviewCard = ReturnType<typeof cardsFor>[number];

export function reviewPosition(completed: number, previous: number | null) {
  const index = Math.max(0, Math.min(previous ?? completed, completed));
  return { index, browsing: index < completed, canGoBack: index > 0 };
}

export function resumeQueue(cards: ReturnType<typeof matchCards>) {
  const done = cards.filter(c => c.stored?.decision);
  return {
    cards: [...done, ...cards.filter(c => !c.stored?.decision)],
    history: done.map(c => c.stored?.decision?.decision === "approve" ? "approved" as const : "rejected" as const),
  };
}

export function explainCard(card:ReviewCard) {
  const checks = {
    secret:"Check how credentials are handled and whether they could appear in logs.",
    security:"Check who gains access and what happens when access is denied.",
    data:"Check the destination and which fields leave the application.",
    mutation:"Check the updated state when this operation runs twice.",
  };
  const kinds = new Set<keyof typeof checks>();
  const prose = /\.(?:mdx?|txt|rst|adoc)$/i.test(card.path);
  for (const row of prose ? [] : card.diff.split("\n")) {
    if ((row[0] === "+" || row[0] === "-") && !/^\s*(?:\/\/|#|\*|import\b)/.test(row.slice(1))) {
      for (const kind of detectSensitivity(row.slice(1))) kinds.add(kind);
    }
  }
  const noun = (n:number) => `${n} ${n===1?"line":"lines"}`;
  const scope = !prose && card.header.split("@@")[2]?.trim().slice(0,80);
  const change = card.added && card.deleted ? `Replaces ${noun(card.deleted)} with ${noun(card.added)}` :
    card.added ? `Adds ${noun(card.added)}` : `Removes ${noun(card.deleted)}`;
  return {
    description:`${change}${scope ? ` near ${scope}` : ` in ${card.path.split("/").pop()}`}.`,
    checks:(Object.keys(checks) as (keyof typeof checks)[]).filter(k=>kinds.has(k)).map(k=>checks[k]),
  };
}

export function matchCards(cards: ReviewCard[], hunks: HunkItem[]) {
  const lookup = new Map(hunks.map(h => [`${h.filePath}\0${h.header.trimEnd()}`,h]));
  return cards.map(card => ({
    ...card,
    stored: lookup.get(`${card.path}\0${card.header}`),
  }));
}
