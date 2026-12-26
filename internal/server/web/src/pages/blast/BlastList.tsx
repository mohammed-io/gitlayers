import { useMemo } from "react";
import type { BlastNode } from "../../types";
import { Dot } from "../../ui/kit";
import {
  IMPACT_COLOR,
  impactLabel,
  nodeImpact,
  rankBlastNodes,
} from "./graph";

type Props = {
  nodes: BlastNode[];
  selectedNodeId: string | null;
  onPick: (id: string) => void;
};

export function BlastList({ nodes, selectedNodeId, onPick }: Props) {
  const ranked = useMemo(() => rankBlastNodes(nodes), [nodes]);
  return (
    <div className="h-full overflow-y-auto px-4 py-4 xl:px-6">
      <div className="mx-auto max-w-3xl overflow-hidden rounded-lg border border-ink-700 bg-ink-900">
        <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 border-b border-ink-700 px-4 py-3">
          <h2 className="text-sm font-medium text-txt-hi">Components by risk</h2>
          <span className="text-xs text-txt-lo">
            {ranked.length} components · ordered by findings, dependents and size
          </span>
        </div>
        {ranked.map((node) => {
          const impact = nodeImpact(node);
          const findings = node.security?.length ?? 0;
          const selected = selectedNodeId === node.id;
          const secondary = node.kind === "layer" ? node.sub : node.filePath ?? node.sub;
          return (
            <button
              key={node.id}
              type="button"
              onClick={() => onPick(node.id)}
              aria-pressed={selected}
              className={`flex w-full items-start gap-3 border-b border-ink-700 px-4 py-3 text-left last:border-0 hover:bg-ink-800 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-acc-blue ${
                selected ? "bg-ink-800" : ""
              }`}
            >
              <span className="mt-1.5 shrink-0">
                <Dot color={IMPACT_COLOR[impact]} label={impactLabel(impact)} />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm font-medium text-txt-hi">{node.title}</span>
                {secondary ? (
                  <span className="mt-0.5 block truncate font-mono text-xs text-txt-lo">
                    {secondary}
                  </span>
                ) : null}
                <span className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-txt-lo">
                  <span>{node.kind === "layer" ? "Layer" : "File"}</span>
                  <span>{impactLabel(impact)}</span>
                  <span>{node.lines ?? 0} lines</span>
                  {findings > 0 ? (
                    <span className="text-crit">
                      {findings} {findings === 1 ? "finding" : "findings"}
                    </span>
                  ) : null}
                  {node.dependents != null ? (
                    <span>
                      {node.dependents} dependent{node.dependents === 1 ? "" : "s"}
                    </span>
                  ) : null}
                </span>
              </span>
            </button>
          );
        })}
      </div>
    </div>
  );
}
