// Pages live at real paths (/project/<id>/files?file=a#L12). Route strings are
// written with a leading "#" ("#/project/<id>/files?file=a#L12"), the form the
// parsers take; this module is the only place that maps them to the address
// bar. The "#" fragment of a path is left for the line to jump to.

const CHANGED = "letsreview:location";

/** The current route string, "" at the bare URL. */
export function appLocation(): string {
  const { pathname, search, hash } = window.location;
  // Links from before path routing carried the whole route after "#".
  if (hash.startsWith("#/")) return hash;
  return pathname === "/" && !search ? "" : `#${pathname}${search}${hash}`;
}

export function appPath(route: string): string {
  return route.replace(/^#/, "") || "/";
}

export function setAppLocation(route: string, { replace = false } = {}) {
  window.history[replace ? "replaceState" : "pushState"](null, "", appPath(route));
  window.dispatchEvent(new Event(CHANGED));
}

export function subscribeLocation(onChange: () => void): () => void {
  const events = ["popstate", "hashchange", CHANGED];
  events.forEach((e) => window.addEventListener(e, onChange));
  return () => events.forEach((e) => window.removeEventListener(e, onChange));
}

/** Keeps in-app <a href="/…"> clicks inside the page and upgrades old links. */
export function startRouting() {
  const upgrade = () => {
    if (window.location.hash.startsWith("#/")) setAppLocation(window.location.hash, { replace: true });
  };
  upgrade();
  window.addEventListener("hashchange", upgrade);
  document.addEventListener("click", (e) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const link = (e.target as Element).closest?.("a");
    const to = link?.getAttribute("href");
    if (!to?.startsWith("/") || to.startsWith("//") || to.startsWith("/api/") || link?.target) return;
    e.preventDefault();
    setAppLocation(`#${to}`);
  });
}
