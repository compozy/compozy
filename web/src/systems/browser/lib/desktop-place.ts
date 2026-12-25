import { isRenderedElement, SCROLL_RESTORE_EVENT } from "@/lib/scroll-owner";

export function isShown(element: HTMLElement) {
  return (
    isRenderedElement(element) &&
    element.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })
  );
}

/** Calls `place` after each change that can move, resize, hide or lock one of the elements. */
export function watchPlace(elements: Iterable<HTMLElement>, place: () => void) {
  let frame = 0;
  const schedule = () => {
    if (!frame)
      frame = requestAnimationFrame(() => {
        frame = 0;
        place();
      });
  };
  const sizes = new ResizeObserver(() => place());
  const changes = new MutationObserver(records => {
    if (records.some(record => record.attributeName === "inert")) place();
    else schedule();
  });
  window.addEventListener("scroll", schedule, true);
  window.addEventListener("resize", schedule);
  document.addEventListener("transitionend", schedule, true);
  for (const element of elements) {
    for (let node: HTMLElement | null = element; node; node = node.parentElement) {
      sizes.observe(node);
      changes.observe(node, {
        attributes: true,
        attributeFilter: ["class", "style", "hidden", "inert", "aria-hidden"],
      });
    }
  }
  return () => {
    cancelAnimationFrame(frame);
    sizes.disconnect();
    changes.disconnect();
    window.removeEventListener("scroll", schedule, true);
    window.removeEventListener("resize", schedule);
    document.removeEventListener("transitionend", schedule, true);
  };
}

/**
 * Keeps a layer of the document on the place of a pane. It hides and locks with the pane.
 * `moving` gives the elements whose size changes when the pane moves.
 */
export function followPane(
  layer: HTMLElement,
  pane: HTMLElement,
  moving: () => Iterable<HTMLElement> = () => [pane]
) {
  const place = () => {
    const { left, top, width, height } = pane.getBoundingClientRect();
    layer.inert = !!pane.closest("[inert]");
    Object.assign(layer.style, {
      visibility: isShown(pane) ? "visible" : "hidden",
      left: left + "px",
      top: top + "px",
      width: width + "px",
      height: height + "px",
    });
  };
  let stop: (() => void) | undefined;
  // A window that moves gets other parents.
  const follow = () => {
    stop?.();
    stop = watchPlace(moving(), place);
    place();
  };
  document.addEventListener(SCROLL_RESTORE_EVENT, follow, true);
  follow();
  return () => {
    document.removeEventListener(SCROLL_RESTORE_EVENT, follow, true);
    stop?.();
  };
}
