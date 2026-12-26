// Pure helpers for PR descriptions: GFM task toggling, the link policy for
// untrusted markdown, and the plain-text preview for cramped cards. No React
// imports so these run under `node --test`.

const TASK_LINE_RE = /^(\s*(?:[-*+]|\d+[.)])\s+)\[([ xX])\](?=\s|$)/;
const FENCE_OPEN_RE = /^\s*(`{3,}|~{3,})/;

/** Only these schemes may leave the app from PR text. Relative and hash links are dropped. */
const SAFE_PROTOCOLS = new Set(["http:", "https:", "mailto:"]);

/** Returns the URL when it is safe to render as a link, otherwise null. */
export function safeMarkdownHref(raw: string | null | undefined): string | null {
  const value = (raw ?? "").trim();
  // Whitespace and control characters are never valid inside a URL.
  // oxlint-disable-next-line no-control-regex
  if (!value || /[\u0000-\u0020\u007f]/.test(value)) return null;
  try {
    const parsed = new URL(value);
    if (!SAFE_PROTOCOLS.has(parsed.protocol)) return null;
    if (parsed.protocol !== "mailto:" && !parsed.hostname) return null;
    return parsed.href;
  } catch {
    return null;
  }
}

/**
 * Flips the GFM task checkbox on a 1-based source line. Lines that are not
 * task items, or that sit inside a fenced code block, are left untouched.
 */
export function toggleTaskAtLine(source: string, line: number): string {
  const lines = source.split("\n");
  const index = line - 1;
  if (index < 0 || index >= lines.length) return source;
  if (insideFence(lines, index)) return source;
  const match = TASK_LINE_RE.exec(lines[index]);
  if (!match) return source;
  const next = match[2] === " " ? "x" : " ";
  lines[index] = lines[index].replace(TASK_LINE_RE, `${match[1]}[${next}]`);
  return lines.join("\n");
}

function insideFence(lines: string[], target: number): boolean {
  let open: string | null = null;
  for (let i = 0; i < target; i++) {
    const marker = FENCE_OPEN_RE.exec(lines[i])?.[1] ?? null;
    if (open === null) {
      if (marker) open = marker;
    } else if (marker && marker[0] === open[0] && marker.length >= open.length) {
      open = null;
    }
  }
  return open !== null;
}

/** Plain text preview for cramped cards: collapse markdown whitespace. */
export function plainDescription(text: string, limit = 180): string {
  const clean = (text ?? "")
    .replace(/```[\s\S]*?```/g, " [code] ")
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/[#>*_`~-]+/g, " ")
    .replace(/\s+/g, " ")
    .trim();
  if (clean.length <= limit) return clean;
  return `${clean.slice(0, limit - 1).trimEnd()}…`;
}
