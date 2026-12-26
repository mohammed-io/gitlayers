import { useState, type ReactNode } from "react";

export type PickerItem = { id: string; label: string; icon?: ReactNode };

/**
 * Floating chooser anchored under a sidebar heading; it never moves the page.
 * Nothing is written until one of the footer actions is pressed.
 */
export default function PullPicker({
  label,
  items,
  initial,
  single,
  pending,
  loading,
  actions,
  onClose,
}: {
  label: string;
  items: PickerItem[];
  initial: string[];
  single?: boolean;
  pending: boolean;
  loading: boolean;
  actions: { label: string; needsChoice?: boolean; run: (ids: string[]) => void }[];
  onClose: () => void;
}) {
  const [picked, setPicked] = useState(initial);
  const [query, setQuery] = useState("");
  const shown = items.filter((i) => i.label.toLowerCase().includes(query.trim().toLowerCase()));
  const changed = picked.length !== initial.length || picked.some((id) => !initial.includes(id));
  const toggle = (id: string) =>
    setPicked((now) => (now.includes(id) ? now.filter((x) => x !== id) : single ? [id] : [...now, id]));

  return (
    <>
      <button type="button" tabIndex={-1} aria-hidden="true" onClick={onClose} className="fixed inset-0 z-20 cursor-default" />
      <div
        role="dialog"
        aria-label={label}
        onKeyDown={(e) => e.key === "Escape" && onClose()}
        className="absolute inset-x-0 top-full z-30 flex animate-popIn flex-col overflow-hidden rounded-xl border border-ink-500 bg-ink-800 text-xs shadow-float"
      >
        <input
          autoFocus
          aria-label={`Filter ${label.toLowerCase()}`}
          placeholder="Filter…"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          className="h-11 w-full border-b border-ink-600 bg-transparent px-3 text-base text-txt-hi outline-none placeholder:text-txt-lo sm:h-10 sm:text-xs"
        />
        <ul role="listbox" aria-multiselectable={!single} className="max-h-60 overflow-y-auto p-1">
          {loading ? <li className="px-2 py-2 text-txt-lo">Loading…</li> : null}
          {!loading && !shown.length ? <li className="px-2 py-2 text-txt-lo">Nothing to choose.</li> : null}
          {shown.map((item) => {
            const on = picked.includes(item.id);
            return (
              <li key={item.id}>
                <button type="button" role="option" aria-selected={on} onClick={() => toggle(item.id)} className="focus-ring flex min-h-11 w-full items-center gap-2 rounded-md px-2 text-left hover:bg-ink-700 sm:min-h-9">
                  <span aria-hidden="true" className="w-3.5 shrink-0 text-txt-hi">
                    {on ? (
                      <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8"><path d="M3 8.5l3.2 3L13 4.5" /></svg>
                    ) : null}
                  </span>
                  {item.icon}
                  <span className="min-w-0 flex-1 truncate text-txt-hi">{item.label}</span>
                </button>
              </li>
            );
          })}
        </ul>
        <div className="flex flex-wrap justify-end gap-1.5 border-t border-ink-600 p-2">
          {[...actions].reverse().map((action) => {
            const primary = action === actions[0];
            return (
              <button
                key={action.label}
                type="button"
                disabled={pending || loading || (action.needsChoice ? !picked.length : !changed)}
                onClick={() => action.run(picked)}
                className={`focus-ring min-h-9 rounded-md px-3 text-xs font-semibold disabled:opacity-40 sm:min-h-8 ${primary ? "bg-[#62dfaa] text-[#10281f] hover:bg-[#7ce8bc]" : "text-txt-mid hover:bg-ink-700 hover:text-txt-hi"}`}
              >
                {action.label}
              </button>
            );
          })}
        </div>
      </div>
    </>
  );
}
