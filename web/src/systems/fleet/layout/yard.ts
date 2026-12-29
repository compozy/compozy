/** Free ground between the places of the world. */
import type { PlacePlan } from "../contract";
import { blockedSteps, spanAt, type Shape, type Span } from "./convex";
import type { Point } from "./curve";
import { blockedBy, type Footprint } from "./footprint";

/** Positions to try over the width of the world, next to the ones that a neighbor gives. */
const COLUMNS = 24;
/** World pixels of the first step to each side of the best column, and of the last one. */
const FINE_STEP = { first: 64, last: 2 };

export interface Lot {
  index: number;
  plan: PlacePlan;
  foot: Footprint;
}

export interface Placed extends Lot {
  at: Point;
}

export interface Extent {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

const NOWHERE: Extent = {
  left: Number.POSITIVE_INFINITY,
  top: Number.POSITIVE_INFINITY,
  right: Number.NEGATIVE_INFINITY,
  bottom: Number.NEGATIVE_INFINITY,
};

/** A place that grows to the left stays inside the world, so that strip counts too. */
function around(extent: Extent, { box, left }: Footprint, at: Point): Extent {
  return {
    left: Math.min(extent.left, at.x + left),
    top: Math.min(extent.top, at.y + box.y),
    right: Math.max(extent.right, at.x + box.x + box.width),
    bottom: Math.max(extent.bottom, at.y + box.y + box.height),
  };
}

export const extentOf = (places: readonly Placed[]) =>
  places.reduce((extent, { foot, at }) => around(extent, foot, at), NOWHERE);

/** Ground that one place blocks for another, with its ends for a fast check. */
export interface Block {
  shape: Shape;
  left: number;
  right: number;
}

export function toBlock(shape: Shape): Block {
  let [left, right] = [Number.POSITIVE_INFINITY, Number.NEGATIVE_INFINITY];
  for (const { x } of shape) {
    left = Math.min(left, x);
    right = Math.max(right, x);
  }
  return { shape, left, right };
}

export interface Bounds {
  limit?: Point | null;
  closed?: Shape | null;
}

/** Finds free spots between places. It keeps the ground that each pair blocks. */
export class Yard {
  private readonly blocks = new Map<number, readonly Block[]>();

  constructor(
    private readonly count: number,
    private readonly gap: number
  ) {}

  private blocked(fixed: Lot, moving: Lot): readonly Block[] {
    const key = fixed.index * this.count + moving.index;
    const known = this.blocks.get(key);
    if (known) return known;
    const blocks = blockedBy(fixed.foot, moving.foot, this.gap).map(toBlock);
    this.blocks.set(key, blocks);
    return blocks;
  }

  /**
   * The free spot with the lowest score among the free ends of each column. `floor` is a score
   * that no spot of a column can beat, and `score` can stop at the lowest one so far. `limit`
   * keeps the spot right of and below a point. No spot touches `closed` ground.
   */
  spot(
    lot: Lot,
    places: readonly Placed[],
    score: (at: Point, lowest: number) => number,
    floor: (x: number) => number,
    { limit = null, closed = null }: Bounds = {}
  ): Point {
    let best: Point | null = null;
    let bestScore = Number.POSITIVE_INFINITY;
    const near = places.map(place => ({ at: place.at, blocks: this.blocked(place, lot) }));
    if (closed) {
      near.push({ at: { x: 0, y: 0 }, blocks: [toBlock(blockedSteps(closed, lot.foot.body))] });
    }
    const columns = this.columns(lot, places, near, limit).map(x => ({ x, least: floor(x) }));
    const tryColumn = (x: number) => {
      const spans: Span[] = [];
      for (const { at, blocks } of near) {
        for (const { shape, left, right } of blocks) {
          const step = x - at.x;
          if (step <= left || step >= right) continue;
          const span = spanAt(shape, step);
          if (span) spans.push([span[0] + at.y, span[1] + at.y]);
        }
      }
      const ends =
        spans.length > 0 || limit
          ? freeEnds(spans, limit?.y ?? Number.NEGATIVE_INFINITY)
          : places.map(({ at, foot: { box } }) => {
              const middle = at.y + box.y + box.height / 2;
              return Math.round(middle - lot.foot.box.y - lot.foot.box.height / 2);
            });
      for (const y of ends) {
        const value = score({ x, y }, bestScore);
        if (value < bestScore) [best, bestScore] = [{ x, y }, value];
      }
    };
    for (const { x, least } of columns.sort((a, b) => a.least - b.least)) {
      if (least >= bestScore) break;
      tryColumn(x);
    }
    // The best start is seldom the best spot: the edges are slanted, so a small step can help.
    for (let step = FINE_STEP.first; step >= FINE_STEP.last; step /= 2) {
      const from = (best as Point | null)?.x;
      if (from === undefined) break;
      for (const x of [from - step, from + step]) {
        if ((!limit || x >= limit.x) && floor(x) < bestScore) tryColumn(x);
      }
    }
    return best ?? { x: Math.ceil(limit?.x ?? 0), y: Math.ceil(limit?.y ?? 0) };
  }

  private columns(
    { foot: { box } }: Lot,
    places: readonly Placed[],
    near: readonly { at: Point; blocks: readonly Block[] }[],
    limit: Point | null
  ): readonly number[] {
    const columns = new Set<number>();
    const add = (x: number) => {
      const whole = Math.round(x);
      if (!limit || whole >= limit.x) columns.add(whole);
    };
    const { left, right } = extentOf(places);
    const reach = right - left + box.width;
    for (let step = 0; step <= COLUMNS; step += 1) {
      add(left - box.width - box.x + (reach * step) / COLUMNS);
    }
    for (const { at, foot: other } of places) {
      add(at.x + other.box.x - box.x);
      add(at.x + other.box.x + other.box.width - box.width - box.x);
      add(at.x + other.box.x + (other.box.width - box.width) / 2 - box.x);
    }
    for (const { at, blocks } of near) {
      add(at.x + Math.floor(blocks[0]!.left));
      add(at.x + Math.ceil(blocks[0]!.right));
    }
    if (limit) columns.add(Math.ceil(limit.x));
    return [...columns];
  }
}

/** The whole pixels where the blocked parts of a column end, from `least` on. */
function freeEnds(spans: Span[], least: number): readonly number[] {
  spans.sort((a, b) => a[0] - b[0]);
  const ends: number[] = [];
  let end = least;
  for (const [top, bottom] of spans) {
    if (Math.floor(top) >= Math.ceil(end)) ends.push(Math.ceil(end), Math.floor(top));
    end = Math.max(end, bottom);
  }
  ends.push(Math.ceil(end));
  return ends.filter(Number.isFinite);
}
