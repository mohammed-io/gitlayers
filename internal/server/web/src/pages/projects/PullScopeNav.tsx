import type { GithubView } from "./github-browser-url";

const SCOPES = [
  ["", "Pull requests"],
  ["authored", "Authored by me"],
  ["assigned", "Assigned to me"],
  ["involves", "Involves me"],
  ["review-requested", "Review requests"],
] as const;

export default function PullScopeNav({
  view,
  counts,
  onScope,
  onStacks,
  stackCount,
  chainCount,
}: {
  view: GithubView;
  counts?: { open: number; closed: number };
  onScope: (scope: string) => void;
  onStacks: () => void;
  stackCount: number | null;
  chainCount: number;
}) {
  const item = (on: boolean) =>
    `focus-ring flex min-h-11 shrink-0 items-center justify-between gap-3 whitespace-nowrap rounded-md px-3 text-left text-sm md:min-h-9 ${
      on ? "bg-ink-700 font-semibold text-txt-hi" : "text-txt-mid hover:bg-ink-800 hover:text-txt-hi"
    }`;
  const external = (path: string, label: string) => (
    <a href={`https://github.com/${view.repo}/${path}`} target="_blank" rel="noreferrer noopener" className={item(false)}>
      {label}
    </a>
  );
  const onPulls = view.tab !== "stacks";
  return (
    <nav aria-label="Pull request lists" className="flex shrink-0 gap-0.5 overflow-x-auto border-b border-ink-700 p-2 md:w-52 md:flex-col md:border-b-0 md:border-r">
      {SCOPES.map(([scope, label]) => {
        const on = onPulls && (view.scope ?? "") === scope;
        return (
          <button key={label} type="button" aria-current={on ? "page" : undefined} className={item(on)} onClick={() => onScope(scope)}>
            {label}
            {scope === "" && counts ? <span className="text-xs tabular-nums text-txt-lo">{counts.open}</span> : null}
          </button>
        );
      })}
      <span aria-hidden="true" className="mx-1 my-1 hidden border-t border-ink-700 md:block" />
      <button type="button" aria-current={onPulls ? undefined : "page"} className={item(!onPulls)} onClick={onStacks}>
        Stacks
        {stackCount != null ? (
          <span className="text-xs tabular-nums text-txt-lo" title={`${stackCount} GitHub stacks, ${chainCount} inferred from branches`}>
            {stackCount}
            {chainCount ? (
              <>
                {" + "}
                <span className="text-[#efbd6b]">{chainCount}</span>
                <span className="sr-only"> inferred</span>
              </>
            ) : null}
          </span>
        ) : null}
      </button>
      {external("milestones", "Milestones ↗")}
      {external("labels", "Labels ↗")}
    </nav>
  );
}
