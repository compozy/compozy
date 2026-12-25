export const SCROLL_EPSILON_PX = 1;

/** The masks use physical edges. In RTL the right edge is zero and the left edge is negative. */
export function panelScrollBounds(rail: HTMLElement) {
  const overflow = Math.max(0, rail.scrollWidth - rail.clientWidth);
  return getComputedStyle(rail).direction === "rtl"
    ? { min: -overflow, max: 0 }
    : { min: 0, max: overflow };
}

export function panelScrollEdges(rail: HTMLElement) {
  const { min, max } = panelScrollBounds(rail);
  if (max - min <= SCROLL_EPSILON_PX) {
    return { canScrollLeft: false, canScrollRight: false };
  }
  return {
    canScrollLeft: rail.scrollLeft > min + SCROLL_EPSILON_PX,
    canScrollRight: rail.scrollLeft < max - SCROLL_EPSILON_PX,
  };
}
