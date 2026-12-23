function centered(size: number, view: number): number {
  return Math.max(0, (view - size) / 2);
}

/**
 * Brings a text range of a rendered code line into view: sideways on a long line, or inside a
 * wrapped line taller than the viewport. It moves nothing while the line itself is still out of
 * view. Returns whether the range already was visible, so the caller can check again after a move.
 */
export function revealRange(
  container: HTMLElement,
  line: Element,
  range: Range,
  wrap: boolean
): boolean {
  const view = container.getBoundingClientRect();
  const row = line.getBoundingClientRect();
  if (row.bottom <= view.top || row.top >= view.bottom) return false;
  const target = range.getBoundingClientRect();
  if (wrap) {
    if (target.top >= view.top && target.bottom <= view.bottom) return true;
    container.scrollTop += target.top - view.top - centered(target.height, view.height);
    return false;
  }
  const scroller = line.closest("[data-code]");
  if (!scroller) return true;
  const code = scroller.getBoundingClientRect();
  // The line-number gutter is sticky, so it covers the start of the scrolled code.
  const gutter = scroller.querySelector("[data-gutter]")?.getBoundingClientRect().width ?? 0;
  const left = code.left + gutter;
  if (target.left >= left && target.right <= code.right) return true;
  scroller.scrollLeft += target.left - left - centered(target.width, code.right - left);
  return false;
}
