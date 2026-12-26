import { useEffect, useId, useState } from "react";
import { renderDiagram, type DiagramKind } from "./diagram-render";

type DiagramState =
  | { status: "loading" }
  | { status: "ready"; svg: string }
  | { status: "error"; message: string };

/**
 * Renders a fenced diagram block locally. Failures show the source as plain
 * text next to the engine's message, so a broken diagram never hides content.
 */
export default function Diagram({ kind, source }: { kind: DiagramKind; source: string }) {
  const reactId = useId();
  const [state, setState] = useState<DiagramState>({ status: "loading" });
  const [zoom, setZoom] = useState(1);
  const [showSource, setShowSource] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setState({ status: "loading" });
    setZoom(1);
    setShowSource(false);
    const domId = `diagram-${reactId.replace(/[^a-zA-Z0-9_-]/g, "")}`;
    // Skip effects cancelled before the first render (including StrictMode replay).
    const frame = requestAnimationFrame(() => void renderDiagram(kind, source, domId)
      .then((svg) => {
        if (!cancelled) setState({ status: "ready", svg });
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setState({
            status: "error",
            message: err instanceof Error ? err.message : "Diagram could not be rendered",
          });
        }
      }));
    return () => {
      cancelled = true;
      cancelAnimationFrame(frame);
    };
  }, [kind, source, reactId]);

  if (state.status === "ready") {
    return (
      <div className="my-3 min-w-0 overflow-hidden rounded-md border border-ink-700 bg-ink-900">
        <div className="flex items-center gap-1 border-b border-ink-700 px-2 py-1 text-xs text-txt-mid [&_button]:min-h-8 [&_button]:rounded [&_button]:px-2 [&_button:hover]:bg-ink-700 [&_button:disabled]:opacity-40">
          <button type="button" aria-pressed={showSource} onClick={()=>setShowSource(!showSource)}>{showSource ? "Diagram" : "Source"}</button>
          {!showSource && <>
            <button type="button" className="ml-auto" disabled={zoom===1} onClick={()=>setZoom(1)}>Fit</button>
            <button type="button" aria-label="Zoom out" disabled={zoom===1} onClick={()=>setZoom(zoom/2)}>−</button>
            <span className="tabular-nums">{zoom*100}%</span>
            <button type="button" aria-label="Zoom in" disabled={zoom===32} onClick={()=>setZoom(zoom*2)}>+</button>
          </>}
        </div>
        {showSource ? <pre className="max-h-[65dvh] overflow-auto p-3 text-xs"><code>{source}</code></pre> :
          <div className="max-h-[65dvh] overflow-auto p-3" tabIndex={0}>
            <div role="img" aria-label={`${kind} diagram`} style={{width:`${zoom*100}%`}}
              className="gh-diagram [&_svg]:mx-auto [&_svg]:!h-auto [&_svg]:!w-full [&_svg]:!max-w-none"
              dangerouslySetInnerHTML={{ __html: state.svg }} />
          </div>}
      </div>
    );
  }

  return (
    <div className="my-3">
      {state.status === "error" ? (
        <details className="mb-1 text-xs text-txt-mid">
          <summary className="cursor-pointer">Showing {kind} source · View rendering issue</summary>
          <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-words py-2">{state.message}</pre>
        </details>
      ) : (
        <p className="mb-1 text-2xs text-txt-faint">Rendering {kind} diagram…</p>
      )}
      <pre className="overflow-x-auto rounded-md border border-ink-700 bg-[#0f0f13] p-3 font-mono text-xs leading-5 text-txt-mid">
        <code>{source}</code>
      </pre>
    </div>
  );
}
