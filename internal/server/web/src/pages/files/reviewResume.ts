// ---------- per-project files-view resume position ----------
//
// The Files view remembers the file + vertical offset the reviewer reached,
// keyed by project, so returning to the same project lands where they left
// off. localStorage is best-effort: private mode / quota errors degrade to
// no resume, never to a crash.

export interface ResumePoint {
  file: string;
  /** Pixels scrolled past the top of `file` (may be slightly negative above it). */
  offset: number;
  savedAt?: number;
}

export interface StorageLike {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

const KEY_PREFIX = "letsreview:resume:files:";

export function resumeKey(projectKey: string): string {
  return `${KEY_PREFIX}${encodeURIComponent(projectKey)}`;
}

function defaultStorage(): StorageLike | null {
  try {
    return typeof globalThis.localStorage !== "undefined"
      ? globalThis.localStorage
      : null;
  } catch {
    return null;
  }
}

export function loadResume(
  projectKey: string,
  storage: StorageLike | null = defaultStorage(),
): ResumePoint | null {
  if (!projectKey || !storage) return null;
  try {
    const raw = storage.getItem(resumeKey(projectKey));
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<ResumePoint>;
    if (typeof parsed.file !== "string" || parsed.file.length === 0) return null;
    if (typeof parsed.offset !== "number" || !Number.isFinite(parsed.offset)) return null;
    return {
      file: parsed.file,
      offset: Math.round(parsed.offset),
      savedAt: typeof parsed.savedAt === "number" ? parsed.savedAt : undefined,
    };
  } catch {
    return null;
  }
}

export function saveResume(
  projectKey: string,
  point: { file: string; offset: number },
  storage: StorageLike | null = defaultStorage(),
): void {
  if (!projectKey || !storage || !point.file) return;
  if (!Number.isFinite(point.offset)) return;
  try {
    const payload: ResumePoint = {
      file: point.file,
      offset: Math.round(point.offset),
      savedAt: Date.now(),
    };
    storage.setItem(resumeKey(projectKey), JSON.stringify(payload));
  } catch {
    // Storage unavailable or full — resume just stays in memory this session.
  }
}

export interface ScrollCard {
  file: string;
  /** Content-space top of the card (relative to the scroll container's content). */
  top: number;
}

/**
 * Pick the file owning the current scroll offset: the last card whose top is
 * at or above `scrollTop` (or the first card when above all of them). The
 * returned offset is relative to that card's top, so restore is exact even
 * across reordering.
 */
export function pickAnchor(
  cards: ScrollCard[],
  scrollTop: number,
): { file: string; offset: number } | null {
  if (cards.length === 0) return null;
  let active = cards[0];
  for (const card of cards) {
    if (card.top <= scrollTop) active = card;
    else break;
  }
  return { file: active.file, offset: scrollTop - active.top };
}
