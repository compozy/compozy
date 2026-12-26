import { panelScrollEdges } from "./panel-scroll";

/**
 * A ref callback that fades the ends of a row that scrolls to the side. The visible width, the width
 * of the row and its content can change.
 */
export function observeEdgeFade(rail: HTMLElement | null) {
  if (!rail) return;
  const update = () => {
    const { canScrollLeft: left, canScrollRight: right } = panelScrollEdges(rail);
    const start = left ? "transparent, black 20px" : "black";
    const end = right ? "black calc(100% - 20px), transparent" : "black";
    rail.style.maskImage = left || right ? `linear-gradient(to right, ${start}, ${end})` : "";
  };
  const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(update) : null;
  // Wait for layout before reading scroll geometry during a React commit.
  const observeRow = () => {
    if (!observer) return update();
    observer.observe(rail);
    if (rail.firstElementChild) observer.observe(rail.firstElementChild);
  };
  observeRow();
  const content = new MutationObserver(() => {
    // Release a replaced row. A fresh observation also reports overflow changes at a fixed width.
    observer?.disconnect();
    observeRow();
  });
  content.observe(rail, { childList: true, characterData: true, subtree: true });
  rail.addEventListener("scroll", update, { passive: true });
  return () => {
    observer?.disconnect();
    content.disconnect();
    rail.removeEventListener("scroll", update);
  };
}
