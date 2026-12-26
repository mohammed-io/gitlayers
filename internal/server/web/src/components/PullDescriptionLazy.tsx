import { lazy, Suspense } from "react";
import type { PullDescriptionProps } from "./PullDescription";

// The markdown renderer and its grammars load on first view of a PR
// description. Until then the raw text shows, so nothing blocks on the chunk.
const PullDescription = lazy(() => import("./PullDescription"));

export default function LazyPullDescription(props: PullDescriptionProps) {
  return (
    <Suspense
      fallback={
        <section className={props.className ?? "mt-4 border-t border-ink-700 pt-4"}>
          <h3 className="text-2xs font-semibold uppercase tracking-wide text-txt-faint">
            Description
          </h3>
          {props.body.trim() ? (
            <p className={`mt-2 whitespace-pre-wrap break-words text-sm leading-6 text-txt-mid ${props.bodyClassName ?? ""}`}>
              {props.body}
            </p>
          ) : (
            <p className="mt-2 text-sm text-txt-lo">No description provided.</p>
          )}
        </section>
      }
    >
      <PullDescription {...props} />
    </Suspense>
  );
}
