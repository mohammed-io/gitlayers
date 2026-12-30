/** Jumps glide, unless the reader asked for less motion. */
export function scrollBehavior(): ScrollBehavior {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth";
}

const SCROLL_KEYS = new Set(["ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End", " ", "j", "k"]);

/** A key that moves through the code. Typing in a field never does. */
export function isScrollKey(key: string, target: { tagName?: string; isContentEditable?: boolean } | null): boolean {
  const typing = target?.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target?.tagName ?? "");
  return !typing && SCROLL_KEYS.has(key);
}

/**
 * Calls release when the reader starts scrolling by hand: a wheel, a finger,
 * the scrollbar or a scroll key. A jump's own scrolling raises none of these.
 */
export function onUserScroll(host: HTMLElement, release: () => void): () => void {
  const events = ["wheel", "touchstart", "pointerdown"] as const;
  events.forEach((e) => host.addEventListener(e, release, { passive: true }));
  const onKey = (e: KeyboardEvent) => {
    if (isScrollKey(e.key, e.target as HTMLElement | null)) release();
  };
  window.addEventListener("keydown", onKey);
  return () => {
    events.forEach((e) => host.removeEventListener(e, release));
    window.removeEventListener("keydown", onKey);
  };
}
