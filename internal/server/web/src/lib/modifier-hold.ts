// Hold-to-reveal detector for the shortcut sheet. Holding Cmd or Ctrl alone for
// HOLD_MS opens the sheet; any other key or a pointer press during the hold
// turns it into a chord, which never opens anything.

export const HOLD_MS = 1000;

export type HoldState = "idle" | "pending" | "fired" | "chord";

export type HoldEvent =
  | { type: "keydown"; key: string; repeat: boolean; combined?: boolean }
  | { type: "keyup"; key: string }
  | { type: "pointerdown" }
  | { type: "blur" }
  | { type: "timeout" };

export type HoldEffect = "arm" | "cancel" | "open";

export interface HoldStep {
  state: HoldState;
  effect?: HoldEffect;
}

const isModifier = (key: string) => key === "Meta" || key === "Control";

/** Leaving `pending` must cancel the timer; entering it must arm one. */
function leavePending(next: HoldState): HoldStep {
  return { state: next, effect: "cancel" };
}

export function reduceHold(state: HoldState, event: HoldEvent): HoldStep {
  switch (event.type) {
    case "keydown": {
      if (isModifier(event.key)) {
        if (event.repeat) return { state };
        // Shift/Alt already down means a system chord such as a screenshot.
        if (state === "idle") return event.combined ? { state: "chord" } : { state: "pending", effect: "arm" };
        if (state === "pending") return leavePending("chord");
        return { state };
      }
      return state === "pending" ? leavePending("chord") : { state };
    }
    case "keyup":
      if (!isModifier(event.key)) return { state };
      return state === "pending" ? leavePending("idle") : { state: "idle" };
    case "pointerdown":
      return state === "pending" ? leavePending("chord") : { state };
    case "blur":
      return state === "pending" ? leavePending("idle") : { state: "idle" };
    case "timeout":
      return state === "pending" ? { state: "fired", effect: "open" } : { state };
  }
}

/**
 * Wires the reducer to window events and a real timer. Capture phase so a
 * handler that stops propagation (the swipe dialog) cannot hide a chord.
 * Returns the teardown.
 */
export function installModifierHold(
  win: Window,
  onOpen: () => void,
  holdMs: number = HOLD_MS,
): () => void {
  let state: HoldState = "idle";
  let timer: ReturnType<typeof setTimeout> | undefined;

  const focused = () =>
    win.document.hasFocus() && win.document.visibilityState === "visible";

  const dispatch = (event: HoldEvent) => {
    const step = reduceHold(state, event);
    state = step.state;
    if (step.effect === "arm") {
      // The OS can take focus without sending keyup, so check again on expiry.
      timer = win.setTimeout(
        () => dispatch({ type: focused() ? "timeout" : "blur" }),
        holdMs,
      );
    }
    if (step.effect === "cancel") {
      win.clearTimeout(timer);
      timer = undefined;
    }
    if (step.effect === "open") onOpen();
  };

  const onKeyDown = (e: KeyboardEvent) =>
    dispatch({
      type: "keydown",
      key: e.key,
      repeat: e.repeat,
      combined: e.shiftKey || e.altKey,
    });
  const onKeyUp = (e: KeyboardEvent) => dispatch({ type: "keyup", key: e.key });
  const onPointer = () => dispatch({ type: "pointerdown" });
  const onBlur = () => dispatch({ type: "blur" });

  win.addEventListener("keydown", onKeyDown, true);
  win.addEventListener("keyup", onKeyUp, true);
  win.addEventListener("pointerdown", onPointer, true);
  win.addEventListener("blur", onBlur);
  win.document.addEventListener("visibilitychange", onBlur);

  return () => {
    win.removeEventListener("keydown", onKeyDown, true);
    win.removeEventListener("keyup", onKeyUp, true);
    win.removeEventListener("pointerdown", onPointer, true);
    win.removeEventListener("blur", onBlur);
    win.document.removeEventListener("visibilitychange", onBlur);
    win.clearTimeout(timer);
  };
}
