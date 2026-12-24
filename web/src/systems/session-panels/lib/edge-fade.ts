import { panelScrollEdges } from "./panel-scroll";

/**
 * A ref callback that fades the ends of a row that scrolls to the side. Both the visible width and the
 * width of the row can change.
 */
export function observeEdgeFade(rail: HTMLElement | null) {
  if (!rail) return;
  const update = () => {
    const { canScrollLeft: left, canScrollRight: right } = panelScrollEdges(rail);
    const start = left ? "transparent, black 20px" : "black";
    const end = right ? "black calc(100% - 20px), transparent" : "black";
    rail.style.maskImage = left || right ? `linear-gradient(to right, ${start}, ${end})` : "";
  };
  update();
  const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(update) : null;
  observer?.observe(rail);
  if (rail.firstElementChild) observer?.observe(rail.firstElementChild);
  rail.addEventListener("scroll", update, { passive: true });
  return () => {
    observer?.disconnect();
    rail.removeEventListener("scroll", update);
  };
}
