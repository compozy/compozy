import * as React from "react";

/**
 * The focus ring of a scroller, for the positioned element around it. The content of a viewer is
 * opaque, so it would cover an inset ring on the scroller itself.
 */
export const SCROLLER_FOCUS_RING =
  "after:pointer-events-none after:absolute after:inset-0 after:z-10 has-[>:focus-visible]:after:shadow-focus-inset";

/**
 * Makes Pierre's scroller a tab stop, so the arrow, Page and Space keys scroll the code. Pierre
 * sets `tabindex="-1"` on it and takes no other attribute. A `label` also names it, as a group.
 */
export function useScrollerFocus(
  scrollerRef: React.RefObject<HTMLElement | null>,
  label: string | undefined
): void {
  React.useLayoutEffect(() => {
    const scroller = scrollerRef.current;
    if (!scroller) return;
    scroller.setAttribute("tabindex", "0");
    if (label) {
      scroller.setAttribute("role", "group");
      scroller.setAttribute("aria-label", label);
    } else {
      scroller.removeAttribute("role");
      scroller.removeAttribute("aria-label");
    }
  }, [scrollerRef, label]);
}
