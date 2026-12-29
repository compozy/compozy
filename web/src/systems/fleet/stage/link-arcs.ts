/** The shapes that a line between two places can have: simple arcs, and two lanes of one arc. */
import type { Curve, Point } from "../layout/curve";

/** Height of a line over the straight way at its two ends, as a part of its length. */
const HEIGHTS = [0.06, 0.12, 0.18, 0.26, 0.38, 0.55, 0.75, 1];
/** Where a handle stands along the straight way. A small number makes a steep end. */
const LEANS = [1 / 3, 0.08];
const SIDES = [1, -1];
const COST = { height: 1.6, uneven: 0.8, steep: 0.35, below: 0.4 };
/** How much of its two handles a cubic curve has at its middle. */
const HANDLE_SHARE = 3 / 8;
/** A lane changes the handles of its arc by this part at most. */
const MOST_GROWTH = 0.6;

export interface ArcShape {
  first: { height: number; lean: number };
  last: { height: number; lean: number };
  /** What the shape itself costs. A low arc over the top is the cheapest. */
  cost: number;
}

/** Every arc. Both ends bend to the same side, so no line makes an S. */
const SHAPES: readonly ArcShape[] = SIDES.flatMap(side =>
  HEIGHTS.flatMap(first =>
    HEIGHTS.flatMap(last =>
      LEANS.flatMap((firstLean, a) =>
        LEANS.map((lastLean, b) => ({
          first: { height: first * side, lean: firstLean },
          last: { height: last * side, lean: lastLean },
          cost:
            Math.max(first, last) * COST.height +
            Math.abs(first - last) * COST.uneven +
            (a + b) * COST.steep +
            (side < 0 ? COST.below : 0),
        }))
      )
    )
  )
);

/** The calmest arc is first. */
export const ARCS: readonly ArcShape[] = [...SHAPES].sort((a, b) => a.cost - b.cost);

const move = (point: Point, by: Point, scale = 1): Point => ({
  x: point.x + by.x * scale,
  y: point.y + by.y * scale,
});
const minus = (a: Point, b: Point): Point => ({ x: a.x - b.x, y: a.y - b.y });
const dot = (a: Point, b: Point) => a.x * b.x + a.y * b.y;

/** A positive height goes up on the screen. */
export function arcOf(from: Point, to: Point, { first, last }: ArcShape): Curve {
  const span = minus(to, from);
  const side = span.x >= 0 ? 1 : -1;
  const up = { x: span.y * side, y: -span.x * side };
  return [
    from,
    move(move(from, span, first.lean), up, first.height),
    move(move(to, span, -last.lean), up, last.height),
    to,
  ];
}

export const reversed = ([a, b, c, d]: Curve): Curve => [d, c, b, a];

/** A quarter turn of a direction, with length 1. */
function sideOf({ x, y }: Point): Point {
  const length = Math.hypot(x, y) || 1;
  return { x: -y / length, y: x / length };
}

/** The same curve, `by` pixels to one side along its full length. */
export function laneOf(curve: Curve, by: number): Curve {
  if (by === 0) return curve;
  const [from, first, last, to] = curve;
  const [out, back] = [minus(first, from), minus(last, to)];
  const start = move(from, sideOf(out), by);
  const end = move(to, sideOf({ x: -back.x, y: -back.y }), by);
  // The handles grow or shrink so that the middle is as far away as the ends.
  const bow = move(out, back);
  const middle = sideOf(minus(move(to, last), move(from, first)));
  const ends = {
    x: (start.x + end.x - from.x - to.x) / 2,
    y: (start.y + end.y - from.y - to.y) / 2,
  };
  const reach = dot(bow, middle) * HANDLE_SHARE;
  const more = Math.abs(reach) < 1 ? 0 : (by - dot(ends, middle)) / reach;
  const grow = 1 + Math.min(MOST_GROWTH, Math.max(-MOST_GROWTH, more));
  return [start, move(start, out, grow), move(end, back, grow), end];
}
