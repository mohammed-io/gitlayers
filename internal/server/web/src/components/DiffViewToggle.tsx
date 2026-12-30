import { setUi, useUi } from "../store";
import { segment, segmentGroup } from "../ui/kit";

/** Unified/Split canvas layout toggle (QALAMIO-51). Persisted in useUi —
 * the choice survives reloads via sessionStorage. */
export function DiffViewToggle() {
  const { diffView } = useUi();
  return (
    <div className={segmentGroup} role="group" aria-label="Diff layout">
      <button
        type="button"
        className={segment(diffView === "unified")}
        onClick={() => setUi({ diffView: "unified" })}
      >
        Unified
      </button>
      <button
        type="button"
        className={segment(diffView === "split")}
        onClick={() => setUi({ diffView: "split" })}
      >
        Split
      </button>
    </div>
  );
}
