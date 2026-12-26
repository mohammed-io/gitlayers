// Policy for SVG produced by local diagram renderers. Diagrams must never make
// network requests or navigate the app away, so every external reference is
// removed: images, foreign HTML, @import, and url(...) pointing off-document.
// Pure string helpers; svg-sanitize.ts applies them through DOMPurify hooks.

/** Tags that can load external content or run code. */
export const FORBIDDEN_SVG_TAGS = ["script", "foreignObject", "image", "feImage", "iframe", "embed", "object", "a"];

/** Only same-document fragment references (`#id`) survive in href attributes. */
export function isSafeSvgHref(value: string): boolean {
  return value.trim().startsWith("#");
}

/** True when an attribute value references a resource outside this document. */
export function hasExternalUrlRef(value: string): boolean {
  return /url\(\s*(?!['"]?#)/i.test(value) || /@import/i.test(value);
}

/** Rewrites external url(...) and @import rules inside CSS text to `none`. */
export function stripExternalCssRefs(css: string): string {
  return css
    .replace(/@import[^;]*;?/gi, "")
    .replace(/url\(\s*(?!['"]?#)[^)]*\)/gi, "none");
}
