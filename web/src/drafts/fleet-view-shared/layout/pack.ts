/** Free positions for rectangles, on a place's grid and on the world plane. */

export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export function rectsTouch(a: Rect, b: Rect, gap: number): boolean {
  return (
    a.x < b.x + b.width + gap &&
    b.x < a.x + a.width + gap &&
    a.y < b.y + b.height + gap &&
    b.y < a.y + a.height + gap
  );
}

/** Starts beside each neighbor or aligned with it. The best free start is one of these. */
function starts(
  size: number,
  near: readonly (readonly [start: number, size: number])[],
  gap: number,
  nudge: number
) {
  const values = new Set([0]);
  for (const [start, length] of near) {
    for (const value of [
      start,
      start + length + gap,
      start + nudge,
      start + length + gap + nudge,
      start - gap - size,
      start + (length - size) / 2,
      start + length - size,
    ]) {
      if (value >= 0) values.add(value);
    }
  }
  return values;
}

/** The free position with the lowest score. `nudge` adds starts a little beyond each neighbor. */
export function bestSpot(
  size: Pick<Rect, "width" | "height">,
  taken: readonly Rect[],
  gap: number,
  isFree: (spot: Rect) => boolean,
  score: (spot: Rect) => number,
  nudge = 0
): Rect | null {
  const xs = starts(
    size.width,
    taken.map(rect => [rect.x, rect.width] as const),
    gap,
    nudge
  );
  const ys = starts(
    size.height,
    taken.map(rect => [rect.y, rect.height] as const),
    gap,
    nudge
  );
  let best: Rect | null = null;
  let bestScore = Number.POSITIVE_INFINITY;
  for (const x of xs) {
    for (const y of ys) {
      const spot = { x, y, width: size.width, height: size.height };
      const value = score(spot);
      if (value < bestScore && isFree(spot)) [best, bestScore] = [spot, value];
    }
  }
  return best;
}
