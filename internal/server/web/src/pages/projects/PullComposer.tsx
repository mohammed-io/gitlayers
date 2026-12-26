import { lazy, Suspense, useRef, useState } from "react";
import type { PullAction } from "../../lib/pull-detail";
import { ConfirmButton } from "./PullControls";

const GithubMarkdown = lazy(() => import("../../components/GithubMarkdown"));

// [label, text before the selection, text after it, prefix every line]
const TOOLS: [string, string, string, boolean?][] = [
  ["Heading", "### ", "", true],
  ["Bold", "**", "**"],
  ["Italic", "_", "_"],
  ["Quote", "> ", "", true],
  ["Code", "`", "`"],
  ["Link", "[", "](url)"],
  ["List", "- ", "", true],
  ["Numbered", "1. ", "", true],
  ["Task", "- [ ] ", "", true],
];

export default function PullComposer({
  url,
  pending,
  canClose,
  run,
}: {
  url: string;
  pending: boolean;
  canClose: boolean;
  run: (action: PullAction, done?: () => void) => void;
}) {
  const [text, setText] = useState("");
  const [preview, setPreview] = useState(false);
  const [attachNote, setAttachNote] = useState(false);
  const field = useRef<HTMLTextAreaElement>(null);

  const apply = (before: string, after: string, perLine?: boolean) => {
    const el = field.current;
    if (!el) return;
    const { selectionStart: from, selectionEnd: to } = el;
    const picked = text.slice(from, to);
    const next = perLine ? picked.split("\n").map((line) => before + line).join("\n") : before + picked + after;
    setText(text.slice(0, from) + next + text.slice(to));
    requestAnimationFrame(() => {
      el.focus();
      el.setSelectionRange(from + before.length, from + before.length + picked.length);
    });
  };
  const send = () => text.trim() && run({ action: "comment", body: text }, () => setText(""));
  const hasFiles = (data: DataTransfer | null) => !!data && data.files.length > 0;
  const tab = (on: boolean) => `focus-ring min-h-9 rounded-md px-3 text-xs font-medium ${on ? "bg-ink-700 text-txt-hi" : "text-txt-lo hover:text-txt-hi"}`;

  return (
    <form
      className="flex flex-col gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        send();
      }}
    >
      <div className="rounded-lg border border-ink-600 bg-ink-900">
        <div className="flex flex-wrap items-center justify-between gap-1 border-b border-ink-700 p-1.5">
          <div className="flex gap-1">
            <button type="button" aria-pressed={!preview} className={tab(!preview)} onClick={() => setPreview(false)}>Write</button>
            <button type="button" aria-pressed={preview} className={tab(preview)} onClick={() => setPreview(true)}>Preview</button>
          </div>
          {preview ? null : (
            <div role="toolbar" aria-label="Formatting" className="flex flex-wrap">
              {TOOLS.map(([label, before, after, perLine]) => (
                <button key={label} type="button" onClick={() => apply(before, after, perLine)} className="focus-ring min-h-9 rounded-md px-2 text-xs text-txt-lo hover:bg-ink-800 hover:text-txt-hi">
                  {label}
                </button>
              ))}
            </div>
          )}
        </div>
        <div className="p-2">
          {preview ? (
            <div className="min-h-28 px-1 text-sm">
              <Suspense fallback={<p className="whitespace-pre-wrap">{text}</p>}>
                {text.trim() ? <GithubMarkdown text={text} /> : <p className="text-txt-lo">Nothing to preview.</p>}
              </Suspense>
            </div>
          ) : (
            <textarea
              ref={field}
              aria-label="Leave a comment"
              placeholder="Leave a comment"
              rows={5}
              value={text}
              onChange={(e) => setText(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                  e.preventDefault();
                  send();
                }
              }}
              onPaste={(e) => hasFiles(e.clipboardData) && setAttachNote(true)}
              onDragOver={(e) => e.preventDefault()}
              onDrop={(e) => {
                if (!hasFiles(e.dataTransfer)) return;
                e.preventDefault();
                setAttachNote(true);
              }}
              className="focus-ring min-h-28 w-full resize-y rounded-md border border-ink-600 bg-ink-950 p-3 text-base leading-6 text-txt-hi placeholder:text-txt-lo sm:text-sm"
            />
          )}
          <p role={attachNote ? "alert" : undefined} className={`px-1 pt-1.5 text-xs leading-5 ${attachNote ? "text-[#efbd6b]" : "text-txt-lo"}`}>
            {attachNote ? "GitHub does not let other apps upload files. " : ""}
            <a href={`${url}#issue-comment-box`} target="_blank" rel="noreferrer noopener" className="focus-ring rounded underline">Add images on GitHub</a>
            , or paste an image link here.
          </p>
        </div>
      </div>
      <div className="flex flex-wrap justify-end gap-2">
        {canClose ? (
          <ConfirmButton label="Close pull request" confirm="Yes, close it" disabled={pending} onConfirm={() => run({ action: "close" })} className="focus-ring min-h-9 rounded-md border border-ink-600 bg-ink-800 px-3 text-sm font-semibold text-crit hover:bg-ink-700 disabled:opacity-50" />
        ) : null}
        <button type="submit" disabled={pending || !text.trim()} className="focus-ring min-h-9 rounded-md bg-[#62dfaa] px-4 text-sm font-semibold text-[#10281f] hover:bg-[#7ce8bc] disabled:opacity-50">
          Comment
        </button>
      </div>
    </form>
  );
}
