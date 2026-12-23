import * as React from "react";

/** How often a hovered stage checks whether a click put the keyboard in its frame. */
const FOCUS_CHECK_MS = 200;

/**
 * Joins an isolated frame to the document around it, which sees no event from inside the frame.
 *
 * - Focus: when the keyboard enters the frame, the frame element emits the `focusin` that
 *   browsers leave out, so a host that activates its window on focus still does. The document's
 *   `blur` reports the first entry. A click that moves from one frame straight to another fires
 *   nothing, so a hovered stage also checks.
 * - Drags: a frame swallows the pointer, which would freeze a splitter or a window drag that
 *   crosses it. While a press that began outside is held, `data-shielded` lets the pointer through.
 */
export function useFrameStage(stageRef: React.RefObject<HTMLElement | null>) {
  React.useEffect(() => {
    const stage = stageRef.current;
    if (!stage) return;
    const controller = new AbortController();
    const { signal } = controller;
    let hover: ReturnType<typeof setInterval> | undefined;
    let settle: ReturnType<typeof setTimeout> | undefined;
    const holdsFocus = () =>
      document.activeElement instanceof HTMLIFrameElement && stage.contains(document.activeElement);
    const announce = () => {
      if (!holdsFocus()) return;
      clearInterval(hover);
      document.activeElement?.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
    };
    const release = () => stage.removeAttribute("data-shielded");

    window.addEventListener(
      "blur",
      () => {
        release();
        // Some browsers move `activeElement` to the frame only after this event.
        clearTimeout(settle);
        settle = setTimeout(announce, 0);
      },
      { signal }
    );
    stage.addEventListener(
      "pointerenter",
      () => {
        clearInterval(hover);
        if (!holdsFocus()) hover = setInterval(announce, FOCUS_CHECK_MS);
      },
      { signal }
    );
    stage.addEventListener("pointerleave", () => clearInterval(hover), { signal });
    document.addEventListener("pointerdown", () => stage.setAttribute("data-shielded", ""), {
      signal,
      capture: true,
    });
    document.addEventListener("pointerup", release, { signal, capture: true });
    document.addEventListener("pointercancel", release, { signal, capture: true });
    return () => {
      controller.abort();
      clearInterval(hover);
      clearTimeout(settle);
    };
  }, [stageRef]);
}
