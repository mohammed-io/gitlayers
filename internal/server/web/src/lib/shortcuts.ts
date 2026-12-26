// Single registry of the desktop keyboard shortcuts the app really handles.
// Buttons render their hint from here and the hold-to-reveal sheet lists it,
// so a hint can never advertise a key that does nothing.

export type ShortcutGroup = "Global" | "Layer review" | "Files" | "Projects";

export const SHORTCUT_GROUPS: readonly ShortcutGroup[] = [
  "Global",
  "Layer review",
  "Files",
  "Projects",
];

/** `mod` is Cmd on Apple platforms and Ctrl elsewhere. */
export interface ShortcutDef {
  id: string;
  keys: readonly string[];
  label: string;
  group: ShortcutGroup;
}

export const SHORTCUTS = [
  { id: "search", keys: ["mod", "K"], label: "Search files and layers", group: "Global" },
  { id: "close", keys: ["Esc"], label: "Close search, drawer or composer", group: "Global" },
  { id: "swipe.approve", keys: ["A"], label: "Approve hunk (or →)", group: "Layer review" },
  { id: "swipe.reject", keys: ["R"], label: "Request changes on hunk (or ←)", group: "Layer review" },
  { id: "swipe.skip", keys: ["S"], label: "Skip hunk", group: "Layer review" },
  { id: "swipe.prev", keys: ["←"], label: "Previous hunk (with Shift)", group: "Layer review" },
  { id: "swipe.next", keys: ["→"], label: "Next hunk (with Shift)", group: "Layer review" },
  { id: "composer.save", keys: ["mod", "Enter"], label: "Save comment", group: "Layer review" },
  { id: "composer.cancel", keys: ["Esc"], label: "Cancel comment", group: "Layer review" },
  { id: "files.down", keys: ["J"], label: "Move cursor down one row", group: "Files" },
  { id: "files.up", keys: ["K"], label: "Move cursor up one row", group: "Files" },
  { id: "files.extend", keys: ["Shift", "J / K"], label: "Extend selection range", group: "Files" },
  { id: "files.comment", keys: ["C"], label: "Comment on cursor or selection", group: "Files" },
  { id: "files.collapse", keys: ["H"], label: "Collapse cursor's file", group: "Files" },
  { id: "files.expand", keys: ["L"], label: "Expand cursor's file", group: "Files" },
  { id: "projects.focus", keys: ["/"], label: "Focus repository or PR input", group: "Projects" },
] as const satisfies readonly ShortcutDef[];

export type ShortcutId = (typeof SHORTCUTS)[number]["id"];

const BY_ID: Record<string, ShortcutDef> = Object.fromEntries(
  SHORTCUTS.map((s) => [s.id, s]),
);

export function shortcutById(id: ShortcutId): ShortcutDef {
  return BY_ID[id];
}

export function isMacPlatform(platform?: string): boolean {
  const value =
    platform ?? (typeof navigator === "undefined" ? "" : navigator.platform);
  return /Mac|iPhone|iPad|iPod/.test(value);
}

export function keyLabel(token: string, mac: boolean): string {
  if (token === "mod") return mac ? "⌘" : "Ctrl";
  if (token === "Enter") return "⏎";
  return token;
}

/** Searchable text: label, group and every spelling a user might type for a key. */
function haystack(def: ShortcutDef): string {
  const spellings = (key: string) =>
    key === "mod"
      ? ["cmd", "command", "ctrl", "control", "⌘"]
      : [key, keyLabel(key, true), keyLabel(key, false)];
  return [def.label, def.group, ...def.keys.flatMap(spellings)]
    .join(" ")
    .toLowerCase();
}

/** Every query token must appear somewhere in the shortcut's text. */
export function filterShortcuts(
  list: readonly ShortcutDef[],
  query: string,
): ShortcutDef[] {
  const tokens = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (tokens.length === 0) return [...list];
  return list.filter((def) => {
    const text = haystack(def);
    return tokens.every((token) => text.includes(token));
  });
}
