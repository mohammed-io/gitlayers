import { useState } from "react";
import type { User } from "../../lib/pull-detail";
import { IconPencil } from "../../ui/icons";

export function Avatar({ user, size = 20 }: { user: User; size?: number }) {
  const [failed, setFailed] = useState(false);
  const src = user.avatarUrl || `https://github.com/${encodeURIComponent(user.login)}.png?size=${size * 2}`;
  return failed ? (
    <span aria-hidden="true" style={{ width: size, height: size }} className="inline-flex shrink-0 items-center justify-center rounded-full bg-ink-700 text-[9px] font-semibold uppercase text-txt-mid">
      {user.login.slice(0, 2)}
    </span>
  ) : (
    <img src={src} alt="" width={size} height={size} onError={() => setFailed(true)} className="shrink-0 rounded-full bg-ink-700" />
  );
}

export function Branch({ name }: { name: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      title={`Copy ${name}`}
      onClick={() =>
        void navigator.clipboard.writeText(name).then(() => {
          setCopied(true);
          window.setTimeout(() => setCopied(false), 1200);
        })
      }
      className="focus-ring inline-flex min-h-7 max-w-[18rem] items-center rounded-md bg-acc-blue/10 px-2 font-mono text-xs text-acc-blue hover:bg-acc-blue/20"
    >
      <span className="truncate">{copied ? "Copied" : name}</span>
    </button>
  );
}

/** A write that cannot be taken back lightly takes a second, explicit click. */
export function ConfirmButton({
  label,
  confirm,
  onConfirm,
  disabled,
  className,
}: {
  label: string;
  confirm: string;
  onConfirm: () => void;
  disabled?: boolean;
  className: string;
}) {
  const [armed, setArmed] = useState(false);
  return armed ? (
    <span className="flex flex-wrap items-center gap-2">
      <button type="button" autoFocus disabled={disabled} className={className} onClick={() => { setArmed(false); onConfirm(); }}>
        {confirm}
      </button>
      <button type="button" className="focus-ring min-h-9 rounded-md px-2 text-xs text-txt-lo hover:text-txt-hi" onClick={() => setArmed(false)}>
        Cancel
      </button>
    </span>
  ) : (
    <button type="button" disabled={disabled} className={className} onClick={() => setArmed(true)}>
      {label}
    </button>
  );
}

export function CopyCommand({ command }: { command: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      title="Copy command"
      onClick={() =>
        void navigator.clipboard.writeText(command).then(() => {
          setCopied(true);
          window.setTimeout(() => setCopied(false), 1200);
        })
      }
      className="focus-ring flex min-h-9 w-full items-center justify-between gap-2 rounded-md border border-ink-600 bg-ink-900 px-2.5 text-left text-xs hover:border-ink-500"
    >
      <code className="min-w-0 truncate font-mono text-txt-hi">{command}</code>
      <span aria-live="polite" className="shrink-0 text-txt-lo">{copied ? "Copied" : "Copy"}</span>
    </button>
  );
}

/** Heading with a pencil; Enter saves, Escape cancels. */
export function PullTitle({
  title,
  canEdit,
  pending,
  onSave,
}: {
  title: string;
  canEdit: boolean;
  pending: boolean;
  onSave: (title: string) => void;
}) {
  const [draft, setDraft] = useState<string | null>(null);
  if (draft !== null) {
    return (
      <form
        className="flex min-w-0 flex-1 flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          const next = draft.trim();
          if (next && next !== title) onSave(next);
          setDraft(null);
        }}
      >
        <input autoFocus aria-label="Pull request title" maxLength={256} value={draft} onChange={(e) => setDraft(e.target.value)} onKeyDown={(e) => e.key === "Escape" && setDraft(null)} className="focus-ring h-10 min-w-0 flex-1 rounded-md border border-ink-600 bg-ink-900 px-3 text-base text-txt-hi" />
        <button type="submit" disabled={pending || !draft.trim()} className="focus-ring min-h-9 rounded-md bg-ink-700 px-3 text-xs font-semibold text-txt-hi hover:bg-ink-600 disabled:opacity-50">Save</button>
        <button type="button" onClick={() => setDraft(null)} className="focus-ring min-h-9 rounded-md px-2 text-xs text-txt-lo hover:text-txt-hi">Cancel</button>
      </form>
    );
  }
  return (
    <div className="flex min-w-0 flex-1 items-start gap-1">
      <h2 className="min-w-0 break-words text-xl font-semibold leading-7 tracking-tight text-txt-hi">{title}</h2>
      {canEdit ? (
        <button type="button" aria-label="Edit title" title="Edit title" onClick={() => setDraft(title)} className="focus-ring inline-flex size-9 shrink-0 items-center justify-center rounded-md text-txt-lo hover:bg-ink-800 hover:text-txt-hi">
          <IconPencil />
        </button>
      ) : null}
    </div>
  );
}
