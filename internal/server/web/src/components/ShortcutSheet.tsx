import { useState } from "react";
import type { KeyboardEvent as ReactKeyboardEvent } from "react";
import { setUi, useUi } from "../store";
import { Kbd } from "../ui/kit";
import { IconSearch } from "../ui/icons";
import {
  SHORTCUT_GROUPS,
  SHORTCUTS,
  filterShortcuts,
  isMacPlatform,
  keyLabel,
  type ShortcutDef,
} from "../lib/shortcuts";

const close = () => setUi({ shortcutsOpen: false });

function ShortcutRow({ def, mac }: { def: ShortcutDef; mac: boolean }) {
  return (
    <li className="flex items-center gap-2.5 rounded-lg px-2 py-2 hover:bg-ink-700">
      <span className="min-w-0 flex-1 truncate text-sm text-txt-hi">{def.label}</span>
      <span className="flex shrink-0 items-center gap-1">
        {def.keys.map((key) => (
          <Kbd key={key}>{keyLabel(key, mac)}</Kbd>
        ))}
      </span>
    </li>
  );
}

/** Mounted only while open, so each opening starts with an empty query. */
function ShortcutPanel() {
  const [query, setQuery] = useState("");
  const mac = isMacPlatform();
  const matches = filterShortcuts(SHORTCUTS, query);
  const groups = SHORTCUT_GROUPS.map((group) => ({
    group,
    rows: matches.filter((def) => def.group === group),
  })).filter((g) => g.rows.length > 0);

  const onKeyDown = (e: ReactKeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Escape") close();
  };

  return (
    <div className="fixed inset-0 z-[100] bg-black/60" onClick={close}>
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Keyboard shortcuts"
        onClick={(e) => e.stopPropagation()}
        className="mx-auto mt-[12vh] w-[560px] max-w-[calc(100vw-24px)] animate-popIn rounded-xl border border-ink-500 bg-ink-800 shadow-float"
      >
        <div className="flex items-center gap-2.5 border-b border-ink-700 px-3.5">
          <IconSearch size={16} className="shrink-0 text-txt-faint" />
          <input
            autoFocus
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={onKeyDown}
            placeholder="Search shortcuts…"
            aria-label="Search shortcuts"
            className="h-12 w-full bg-transparent text-sm text-txt-hi outline-none placeholder:text-txt-faint"
          />
          <Kbd>esc</Kbd>
        </div>
        <div className="max-h-[52vh] overflow-y-auto p-1.5">
          {groups.map(({ group, rows }) => (
            <section key={group}>
              <div className="px-2 pb-1 pt-2 text-2xs font-semibold uppercase tracking-wider text-txt-faint">
                {group}
              </div>
              <ul>
                {rows.map((def) => (
                  <ShortcutRow key={def.id} def={def} mac={mac} />
                ))}
              </ul>
            </section>
          ))}
          {groups.length === 0 ? (
            <div className="px-3 py-6 text-center text-sm text-txt-faint">
              No shortcuts match &ldquo;{query}&rdquo;
            </div>
          ) : null}
        </div>
      </div>
    </div>
  );
}

export default function ShortcutSheet() {
  const { shortcutsOpen } = useUi();
  return shortcutsOpen ? <ShortcutPanel /> : null;
}
