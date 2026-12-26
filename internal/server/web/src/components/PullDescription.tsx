import { useId, useState } from "react";
import GithubMarkdown from "./GithubMarkdown";
import { IconPencil } from "../ui/icons";
import { toggleTaskAtLine } from "../lib/pull-description";
import {
  PullApiError,
  pullErrorMessage,
  updatePullDescription,
} from "../pages/projects/github-browser-api";

export interface PullDescriptionProps {
  /** Canonical PR URL (github.com/{owner}/{repo}/pull/{number}). */
  url: string;
  /** Latest known GitHub body. Parents remount (key) when the PR changes. */
  body: string;
  bodyClassName?: string;
  className?: string;
  /** Fires with the saved body after GitHub accepts a write. */
  onSaved?: (body: string) => void;
}

const PULL_DESCRIPTION_SECTION_CLASS = "mt-4 border-t border-ink-700 pt-4";

/**
 * PR description with two write paths, both guarded by expectedBody: editing
 * the whole text, and toggling a task checkbox in place. Every write goes to
 * GitHub; nothing is kept locally except the last body GitHub returned.
 */
const SERIF = "font-['Merriweather_Variable',Merriweather,Georgia,serif]";

export default function PullDescription({
  url,
  body,
  bodyClassName = "",
  className = PULL_DESCRIPTION_SECTION_CLASS,
  onSaved,
}: PullDescriptionProps) {
  const headingID = useId();
  const fieldID = useId();
  const [current, setCurrent] = useState(body);
  // A reading preference, so it follows the reader across pull requests.
  const [serif, setSerif] = useState(() => localStorage.getItem("lr-description-font") === "serif");
  const chooseFont = (next: boolean) => {
    localStorage.setItem("lr-description-font", next ? "serif" : "sans");
    setSerif(next);
  };
  const [draft, setDraft] = useState(body);
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const write = async (next: string, expected: string): Promise<boolean> => {
    setBusy(true);
    setError(null);
    try {
      const saved = await updatePullDescription({ url, body: next, expectedBody: expected });
      setCurrent(saved);
      onSaved?.(saved);
      return true;
    } catch (err) {
      // A 409 carries GitHub's current body. Adopt it so Cancel shows the
      // latest text; the reader's draft is kept untouched.
      if (err instanceof PullApiError && err.status === 409 && err.body !== undefined) {
        setCurrent(err.body);
      }
      setError(pullErrorMessage(err));
      return false;
    } finally {
      setBusy(false);
    }
  };

  const onToggleTask = (line: number) => {
    const next = toggleTaskAtLine(current, line);
    if (next !== current) void write(next, current);
  };

  const startEdit = () => {
    setDraft(current);
    setError(null);
    setEditing(true);
  };

  const cancel = () => {
    setDraft(current);
    setError(null);
    setEditing(false);
  };

  const save = async () => {
    if (busy) return;
    if (draft === current) {
      setEditing(false);
      return;
    }
    if (await write(draft, current)) setEditing(false);
  };

  return (
    <section aria-labelledby={headingID} className={className}>
      <div className="flex items-center justify-between gap-2">
        <h3
          id={headingID}
          className="text-2xs font-semibold uppercase tracking-wide text-txt-faint"
        >
          Description
        </h3>
        {editing ? null : (
          <div className="flex items-center gap-2">
            <div role="group" aria-label="Description font" className="flex rounded-md border border-ink-600 p-0.5">
              {[false, true].map((value) => (
                <button
                  key={String(value)}
                  type="button"
                  aria-pressed={serif === value}
                  onClick={() => chooseFont(value)}
                  className={`focus-ring min-h-7 rounded px-2 text-xs ${value ? SERIF : "font-sans"} ${serif === value ? "bg-ink-700 text-txt-hi" : "text-txt-lo hover:text-txt-hi"}`}
                >
                  {value ? "Serif" : "Sans"}
                </button>
              ))}
            </div>
            {busy ? <span className="text-2xs text-txt-faint">Saving…</span> : null}
            <button
              type="button"
              onClick={startEdit}
              disabled={busy}
              aria-label="Edit description"
              title="Edit description"
              className="focus-ring inline-flex size-9 items-center justify-center rounded-md text-txt-mid hover:bg-ink-800 hover:text-txt-hi disabled:opacity-60"
            >
              <IconPencil />
            </button>
          </div>
        )}
      </div>

      {error ? (
        <div
          role="alert"
          className="mt-2 rounded-lg border border-crit/40 bg-crit/10 px-3 py-2 text-xs leading-5 text-txt-hi"
        >
          {error}
        </div>
      ) : null}

      {editing ? (
        <form
          className="mt-2 flex flex-col gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            void save();
          }}
        >
          <label htmlFor={fieldID} className="sr-only">
            Pull request description markdown
          </label>
          <textarea
            id={fieldID}
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
            disabled={busy}
            rows={12}
            spellCheck={false}
            onKeyDown={(event) => {
              if (event.key === "Escape") cancel();
              if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
                event.preventDefault();
                void save();
              }
            }}
            className="focus-ring min-h-48 w-full resize-y rounded-md border border-ink-600 bg-ink-900 p-3 font-mono text-xs leading-5 text-txt-hi placeholder:text-txt-faint disabled:opacity-70"
          />
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="submit"
              disabled={busy}
              className="focus-ring inline-flex min-h-9 items-center rounded-lg bg-[#62dfaa] px-3 text-xs font-semibold text-[#10281f] transition-colors hover:bg-[#7ce8bc] disabled:cursor-wait disabled:opacity-70"
            >
              {busy ? "Saving…" : "Save"}
            </button>
            <button
              type="button"
              onClick={cancel}
              disabled={busy}
              className="focus-ring inline-flex min-h-9 items-center rounded-lg px-3 text-xs font-medium text-txt-mid hover:bg-ink-800 hover:text-txt-hi disabled:opacity-60"
            >
              Cancel
            </button>
            <span className="text-2xs text-txt-faint">Saves to GitHub · Ctrl/⌘+Enter to save · Esc to cancel</span>
          </div>
        </form>
      ) : current.trim() ? (
        <div className={`mt-2 pr-1 ${serif ? SERIF : ""} ${bodyClassName}`}>
          <GithubMarkdown text={current} onToggleTask={onToggleTask} tasksDisabled={busy} />
        </div>
      ) : (
        <p className="mt-2 text-sm text-txt-lo">No description provided.</p>
      )}
    </section>
  );
}
