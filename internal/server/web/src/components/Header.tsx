import { navigate, useRoute } from "../router";
import { routeToHash } from "../types";
import { Popover } from "../ui/kit";
import {
  submitReview,
  unresolvedCount,
  useReview,
  useSessionStaleness,
} from "../lib/feedback";
import { StaleBadge } from "./StaleBadge";
import Brand from "./Brand";
import { IconArrowUpRight, IconChevronDown, IconComment } from "../ui/icons";

function MenuIcon() {
  return (
    <svg
      width="18"
      height="18"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      aria-hidden="true"
    >
      <path d="M4 7h16M4 12h16M4 17h16" />
    </svg>
  );
}

/**
 * The header identity strip: letsreview branding, the live review context and
 * the real letsreview flow — unresolved comments submitted to the MCP agent.
 */
/** Unresolved count and Submit review: in the sidebar on desktop, in the top bar on phones. */
export function HeaderActions({ docked = false }: { docked?: boolean }) {
  const review = useReview();
  const route = useRoute();
  const staleness = useSessionStaleness(review.session?.id ?? null);
  const pending = unresolvedCount(review.feedback);
  const onSubmit = () => {
    void submitReview();
  };
  return (
      <div className={`ml-auto flex shrink-0 items-center gap-2 ${docked ? "" : "px-3 md:px-4"}`}>
        {/* Docked in the sidebar footer there is no room: the sidebar shows it on top. */}
        {!docked && staleness.stale && staleness.staleness ? (
          <StaleBadge staleness={staleness.staleness} />
        ) : null}
        <button
          type="button"
          onClick={() => navigate(routeToHash({ name: "comments", projectID: route.projectID }))}
          title={`${pending} unresolved comments will be sent to the review agent. Open your comments`}
          className="focus-ring flex h-9 items-center gap-1.5 whitespace-nowrap rounded-md px-1 text-sm text-txt-mid hover:bg-ink-800 hover:text-txt-hi"
        >
          <span className="tabular-nums text-txt-hi">{pending}</span>
          <span className={docked ? "sr-only" : "hidden sm:inline"}>unresolved</span><IconComment size={14} />
          <span className="sr-only sm:hidden">unresolved comments</span>
        </button>

        <Popover
          up={docked}
          align="right"
          width={300}
          button={(_open, toggle) => (
            <button
              type="button"
              onClick={toggle}
              aria-haspopup="dialog"
              className="focus-ring flex h-9 shrink-0 items-center gap-1.5 rounded-lg bg-[#62dfaa] px-3 text-sm font-semibold text-[#10281f] transition-colors hover:bg-[#7ce8bc] sm:px-4"
            >
              <span className="sm:hidden">Submit</span>
              <span className="hidden sm:inline">{docked ? "Submit" : "Submit review"}</span>
              <IconArrowUpRight size={14} />
              <IconChevronDown size={12} className={docked ? "hidden" : "hidden opacity-60 lg:block"} />
            </button>
          )}
        >
          {(close) => (
            <div className="p-2.5">
              <div className="text-sm font-semibold text-txt-hi">Submit review</div>
              <p className="mt-1 text-sm text-txt-lo">
                Sends the {pending} unresolved comment{pending === 1 ? "" : "s"} to
                the MCP review agent. Resolved comments are left out.
              </p>
              {review.lastSubmit ? (
                <p className="mt-2 text-2xs text-acc-green">
                  Last submitted {review.lastSubmit.at} · {review.lastSubmit.commentCount}{" "}
                  comment{review.lastSubmit.commentCount === 1 ? "" : "s"}
                </p>
              ) : null}
              <div className="mt-3 flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={onSubmit}
                  disabled={review.submitting || review.status !== "ready"}
                  className="focus-ring min-h-11 rounded-md border border-acc-green/60 px-2.5 text-xs font-medium text-acc-green hover:bg-acc-green/10 disabled:pointer-events-none disabled:opacity-40 sm:min-h-8"
                >
                  {review.submitting ? "Submitting…" : "Submit review"}
                </button>
              </div>
              <div className="mt-3 border-t border-ink-700 pt-2.5">
                <div className="flex items-center gap-1.5 text-xs font-semibold text-txt-hi">
                  <span aria-hidden="true" className="h-1.5 w-1.5 rounded-full bg-[#cbb6ff]" />
                  Publish to GitHub
                </div>
                <p className="mt-1 text-2xs leading-relaxed text-txt-lo">
                  Choose comments, a pull request, and gh CLI or GitHub API on the
                  comments page. Nothing is posted without your confirmation.
                </p>
                <button
                  type="button"
                  onClick={() => {
                    close();
                    navigate(
                      routeToHash({ name: "comments", projectID: route.projectID }),
                    );
                  }}
                  disabled={review.status !== "ready"}
                  className="focus-ring mt-2 inline-flex min-h-11 w-full items-center justify-center rounded-md border border-ink-500 px-2.5 text-xs font-medium text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi disabled:opacity-40 sm:min-h-8"
                >
                  Publish to GitHub…
                </button>
              </div>
            </div>
          )}
        </Popover>
      </div>
  );
}

export default function Header({ onOpenSidebar }: { onOpenSidebar?: () => void }) {
  const route = useRoute();
  return (
    <header
      className="lr-header relative z-30 flex h-12 shrink-0 items-stretch border-b border-ink-700 bg-ink-950"
    >
      <div
        className="lr-header-brand flex shrink-0 items-center gap-2 px-4"
      >
        <button
          type="button"
          onClick={onOpenSidebar}
          aria-label="Open navigation"
          className="lr-icon-button focus-ring inline-flex items-center justify-center rounded-md text-txt-mid transition-colors hover:bg-ink-700 hover:text-txt-hi lg:hidden"
        >
          <MenuIcon />
        </button>
        <button
          type="button"
          onClick={() =>
            navigate(routeToHash({ name: "overview", projectID: route.projectID }))
          }
          aria-label="letsreview overview"
          className="focus-ring flex min-w-0 items-center rounded-md"
        >
          <Brand />
        </button>
      </div>

      <HeaderActions />
    </header>
  );
}
