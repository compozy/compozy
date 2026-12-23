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
    let hover: ReturnType<typeof setInterval> | undefined;
    let settle: ReturnType<typeof setTimeout> | undefined;
    const holdsFocus = () =>
      document.activeElement instanceof HTMLIFrameElement && stage.contains(document.activeElement);
    const announce = () => {
      if (!holdsFocus()) return;
      clearInterval(hover);
      document.activeElement?.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
    };
    const shield = () => stage.setAttribute("data-shielded", "");
    const release = () => stage.removeAttribute("data-shielded");
    const onBlur = () => {
      release();
      // Some browsers move `activeElement` to the frame only after this event.
      clearTimeout(settle);
      settle = setTimeout(announce, 0);
    };
    const onPointerEnter = () => {
      clearInterval(hover);
      if (!holdsFocus()) hover = setInterval(announce, FOCUS_CHECK_MS);
    };
    const onPointerLeave = () => clearInterval(hover);

    window.addEventListener("blur", onBlur);
    stage.addEventListener("pointerenter", onPointerEnter);
    stage.addEventListener("pointerleave", onPointerLeave);
    document.addEventListener("pointerdown", shield, true);
    document.addEventListener("pointerup", release, true);
    document.addEventListener("pointercancel", release, true);
    return () => {
      clearInterval(hover);
      clearTimeout(settle);
      window.removeEventListener("blur", onBlur);
      stage.removeEventListener("pointerenter", onPointerEnter);
      stage.removeEventListener("pointerleave", onPointerLeave);
      document.removeEventListener("pointerdown", shield, true);
      document.removeEventListener("pointerup", release, true);
      document.removeEventListener("pointercancel", release, true);
    };
  }, [stageRef]);
}
