import { createContext, isValidElement, useContext, useMemo, type ReactNode } from "react";
import { SuggestionBlock } from "../pages/layer/blocks";
import Markdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import rehypeHighlight from "rehype-highlight";
import { diagramKindFor } from "./markdown/diagram-render";
import Diagram from "./markdown/Diagram";
import { codeLanguages } from "./markdown/code-languages";
import { safeMarkdownHref } from "../lib/pull-description";
import "./markdown/markdown.css";

// GitHub-flavored markdown for PR descriptions, rendered as React elements.
// Safety rules:
//   - Raw HTML in the source is skipped, never parsed into the DOM.
//   - Links open in a new tab and only for http, https and mailto.
//   - Images are never fetched; they become links, so opening a PR does not
//     send requests to third-party hosts.
//   - Diagram fences render locally (see markdown/diagram-render.ts).
// Loaded lazily by consumers, so react-markdown stays out of the main bundle.

export interface GithubMarkdownProps {
  suggestionPath?: string;
  suggestionStart?: number;
  suggestionEnd?: number;
  text: string;
  className?: string;
  /** Called with the 1-based source line of a task item the reader toggled. */
  onToggleTask?: (line: number) => void;
  /** Disables task checkboxes while a save is in flight. */
  tasksDisabled?: boolean;
}

const LINK =
  "break-words text-acc-blue underline decoration-acc-blue/40 underline-offset-2 hover:decoration-acc-blue";

// remark-gfm's checkbox node carries no source position, so the task's line is
// read from the enclosing list item and handed to the checkbox through context.
const TaskLineContext = createContext<number | undefined>(undefined);

function textOf(node: ReactNode): string {
  if (node === null || node === undefined || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(textOf).join("");
  if (isValidElement<{ children?: ReactNode }>(node)) return textOf(node.props.children);
  return "";
}

function languageOf(className: string | undefined): string {
  return /(?:^|\s)language-([\w+-]+)/.exec(className ?? "")?.[1] ?? "";
}

function makeComponents({
  onToggleTask,
  tasksDisabled,
  suggestionPath, suggestionStart, suggestionEnd,
}: Omit<GithubMarkdownProps, "text">): Components {
  return {
    a: ({ href, children }) => {
      const safe = safeMarkdownHref(href);
      return safe ? (
        <a href={safe} target="_blank" rel="noreferrer noopener" className={LINK}>
          {children}
        </a>
      ) : (
        <span className="break-words text-txt-mid">{children}</span>
      );
    },
    img: ({ src, alt }) => {
      const safe = safeMarkdownHref(src);
      if (!safe) return <span className="text-txt-mid">{alt || "Image"}</span>;
      return (
        <a href={safe} target="_blank" rel="noreferrer noopener" className={LINK}>
          {alt ? `Image: ${alt}` : "Linked image"}
        </a>
      );
    },
    input: ({ type, checked }) => {
      const line = useContext(TaskLineContext);
      if (type !== "checkbox") return null;
      const interactive = !!onToggleTask && line !== undefined && !tasksDisabled;
      return (
        <input
          type="checkbox"
          data-task-line={line}
          checked={Boolean(checked)}
          disabled={!interactive}
          aria-label={checked ? "Completed task" : "Incomplete task"}
          onChange={() => {
            if (interactive) onToggleTask?.(line);
          }}
          className="mt-1 h-3.5 w-3.5 shrink-0 cursor-pointer accent-[#62dfaa] disabled:cursor-default disabled:opacity-70"
        />
      );
    },
    pre: ({ children }) => {
      const code = isValidElement<{ className?: string }>(children) ? children : null;
      const language = languageOf(code?.props.className).toLowerCase();
      if (language === "suggestion") {
        const replacement = textOf(children).replace(/\n$/, "");
        return <SuggestionBlock key={replacement} code={replacement} lang="" filePath={suggestionPath}
          startLine={suggestionStart ?? 0} endLine={suggestionEnd ?? suggestionStart ?? 0} />;
      }
      const kind = diagramKindFor(language);
      if (kind) {
        return <Diagram kind={kind} source={textOf(children).replace(/\n$/, "")} />;
      }
      return (
        <pre className="mt-3 overflow-x-auto rounded-md border border-ink-700 bg-[#0f0f13] p-3 font-mono text-xs leading-5 text-txt-mid first:mt-0">
          {children}
        </pre>
      );
    },
    code: ({ className, children }) =>
      className ? (
        <code className={className}>{children}</code>
      ) : (
        <code className="rounded border border-ink-600 bg-ink-800 px-1 py-px font-mono text-[0.85em] text-txt-hi">
          {children}
        </code>
      ),
    h1: ({ children }) => (
      <h3 className="mt-5 text-lg font-semibold leading-7 text-txt-hi first:mt-0">{children}</h3>
    ),
    h2: ({ children }) => (
      <h3 className="mt-5 text-base font-semibold leading-6 text-txt-hi first:mt-0">{children}</h3>
    ),
    h3: ({ children }) => (
      <h4 className="mt-4 text-sm font-semibold leading-5 text-txt-hi first:mt-0">{children}</h4>
    ),
    h4: ({ children }) => (
      <h4 className="mt-4 text-sm font-semibold leading-5 text-txt-hi first:mt-0">{children}</h4>
    ),
    h5: ({ children }) => (
      <h5 className="mt-4 text-xs font-semibold uppercase tracking-wide text-txt-mid first:mt-0">
        {children}
      </h5>
    ),
    h6: ({ children }) => (
      <h5 className="mt-4 text-xs font-semibold uppercase tracking-wide text-txt-mid first:mt-0">
        {children}
      </h5>
    ),
    p: ({ children }) => (
      <p className="mt-3 text-sm leading-6 text-txt-mid first:mt-0">{children}</p>
    ),
    ul: ({ className, children }) => {
      const tasks = className?.includes("contains-task-list");
      return (
        <ul
          className={`mt-3 flex flex-col gap-1.5 text-sm leading-6 text-txt-mid first:mt-0 ${
            tasks ? "pl-0.5" : "list-disc pl-5"
          }`}
        >
          {children}
        </ul>
      );
    },
    ol: ({ start, children }) => (
      <ol
        start={start}
        className="mt-3 flex list-decimal flex-col gap-1.5 pl-5 text-sm leading-6 text-txt-mid first:mt-0"
      >
        {children}
      </ol>
    ),
    li: ({ className, children, node }) => {
      const task = className?.includes("task-list-item");
      return (
        <TaskLineContext.Provider value={task ? node?.position?.start.line : undefined}>
          <li className={task ? "flex list-none items-start gap-2 pl-0" : "pl-1"}>{children}</li>
        </TaskLineContext.Provider>
      );
    },
    blockquote: ({ children }) => (
      <blockquote className="mt-3 border-l-2 border-ink-500 pl-3 text-sm leading-6 text-txt-lo first:mt-0">
        {children}
      </blockquote>
    ),
    hr: () => <hr className="my-4 border-ink-700" />,
    table: ({ children }) => (
      <div className="mt-3 max-w-full overflow-x-auto first:mt-0">
        <table className="min-w-full border-collapse text-left text-xs text-txt-mid">{children}</table>
      </div>
    ),
    th: ({ children, style }) => (
      <th
        style={style}
        className="border border-ink-700 bg-ink-850 px-2 py-1 font-semibold text-txt-hi"
      >
        {children}
      </th>
    ),
    td: ({ children, style }) => (
      <td style={style} className="border border-ink-700 px-2 py-1 align-top">
        {children}
      </td>
    ),
    del: ({ children }) => <del className="text-txt-lo">{children}</del>,
    strong: ({ children }) => <strong className="font-semibold text-txt-hi">{children}</strong>,
  };
}

export default function GithubMarkdown({
  text,
  className = "",
  onToggleTask,
  tasksDisabled,
  suggestionPath, suggestionStart, suggestionEnd,
}: GithubMarkdownProps) {
  const components = useMemo(() => makeComponents({
    onToggleTask, tasksDisabled, suggestionPath, suggestionStart, suggestionEnd,
  }), [onToggleTask, tasksDisabled, suggestionPath, suggestionStart, suggestionEnd]);
  const source = text ?? "";
  if (!source.trim()) return null;
  return (
    <div className={`gh-md min-w-0 break-words ${className}`}>
      <Markdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[[rehypeHighlight, { languages: codeLanguages, detect: false, ignoreMissing: true }]]}
        skipHtml
        urlTransform={(url) => safeMarkdownHref(url) ?? ""}
        components={components}
      >
        {source}
      </Markdown>
    </div>
  );
}
