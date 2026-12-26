import { sanitizeSvg } from "./svg-sanitize";

// Local diagram rendering. Both engines are dynamic imports so their bundles
// load only when a PR description actually contains that diagram language.
// Nothing here fetches from the network: Mermaid runs in strict mode with
// sanitized SVG output, and Graphviz is compiled to WebAssembly inside the bundle.

export type DiagramKind = "mermaid" | "graphviz";

const DIAGRAM_LANGUAGES: Record<string, DiagramKind> = {
  mermaid: "mermaid",
  dot: "graphviz",
  graphviz: "graphviz",
};

/** Diagram engine for a fenced-code language tag, or null for ordinary code. */
export function diagramKindFor(language: string): DiagramKind | null {
  return DIAGRAM_LANGUAGES[language.toLowerCase()] ?? null;
}

type MermaidModule = typeof import("mermaid").default;

let mermaidPromise: Promise<MermaidModule> | null = null;

function loadMermaid(): Promise<MermaidModule> {
  mermaidPromise ??= import("mermaid").then(({ default: mermaid }) => {
    mermaid.initialize({
      startOnLoad: false,
      securityLevel: "strict",
      theme: "dark",
      // A PR body can contain 65,536 Unicode characters (two UTF-16 units
      // each). Keep the separate graph and layout work limits intact.
      maxTextSize: 131_072,
    });
    return mermaid;
  });
  return mermaidPromise;
}

let graphvizPromise: Promise<import("@hpcc-js/wasm-graphviz").Graphviz> | null = null;

function loadGraphviz() {
  graphvizPromise ??= import("@hpcc-js/wasm-graphviz").then(({ Graphviz }) => Graphviz.load());
  return graphvizPromise;
}

/** Renders diagram source to sanitized SVG markup. Rejects with the engine's error. */
export async function renderDiagram(kind: DiagramKind, source: string, id: string): Promise<string> {
  if (kind === "mermaid") {
    const mermaid = await loadMermaid();
    const { svg } = await mermaid.render(id, source);
    return sanitizeSvg(svg);
  }
  const graphviz = await loadGraphviz();
  return sanitizeSvg(graphviz.dot(source));
}
