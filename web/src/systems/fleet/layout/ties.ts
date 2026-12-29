/**
 * What two computers have to do with each other on the map. Lines run between places that send
 * messages, so those places stand near each other and no other place stands under their line. A
 * computer that does not answer stands outside the others.
 */
import type { FleetSnapshot, PlaceMetrics, PlacePlan } from "../contract";
import { computerById } from "../lib/selectors";
import { blockedSteps, holds, outlineOf, padded, spanAt, type Shape } from "./convex";
import { curveAt, type Point } from "./curve";
import { openCurve, placeLinkEnds } from "./links";
import { toBlock, type Lot, type Placed } from "./yard";

/** A line between two places. The ends count from the origins of the places. */
interface Tie {
  from: number;
  to: number;
  start: Point;
  end: Point;
}

interface Line {
  from: number;
  to: number;
  points: readonly Point[];
}

/** What a line over its own place counts, against one over another place. */
const OWN_SHARE = 0.3;
/** World pixels around the lines, for the name that a style draws at the edge of a place. */
const LINE_ROOM = { x: 40, y: 56 };
/** Two shapes this near only touch. World pixels. */
const EDGE = 0.01;
/** Parts of a line to test. Its ends stand on their own places. */
const SAMPLES = [0.15, 0.3, 0.4, 0.5, 0.6, 0.7, 0.85];

const add = (a: Point, b: Point): Point => ({ x: a.x + b.x, y: a.y + b.y });

function lineOf({ from, to, start, end }: Tie, a: Point, b: Point): Line {
  const curve = openCurve(add(a, start), add(b, end));
  return { from, to, points: SAMPLES.map(part => curveAt(curve, part)) };
}

/**
 * How much a line covers: one for each of these places that it passes over, and a part for the
 * way over its own two ends, where it can cross a character.
 */
function weightOf({ from, to, points }: Line, places: readonly Placed[]): number {
  let weight = 0;
  for (const { index, foot, at } of places) {
    const { x: left, y: top, width, height } = foot.box;
    const isUnder = (point: Point) => {
      const [x, y] = [point.x - at.x, point.y - at.y];
      if (x < left || y < top || x > left + width || y > top + height) return false;
      return holds(foot.body, { x, y });
    };
    if (index === from || index === to) {
      weight += (points.filter(isUnder).length / points.length) * OWN_SHARE;
    } else if (points.some(isUnder)) weight += 1;
  }
  return weight;
}

function centerOf({ foot: { box }, at }: Placed): Point {
  return { x: at.x + box.x + box.width / 2, y: at.y + box.y + box.height / 2 };
}

export class Ties {
  private readonly ties: readonly Tie[];
  private readonly away: ReadonlySet<number>;

  constructor(plans: readonly PlacePlan[], snapshot: FleetSnapshot, metrics: PlaceMetrics) {
    const ends = placeLinkEnds(snapshot);
    const linked = new Set(ends.flatMap(link => [link.fromSessionId, link.toSessionId]));
    const seats = new Map<string, { index: number; point: Point }>();
    for (const [index, plan] of plans.entries()) {
      for (const seat of plan.seats) {
        for (const id of seat.sessionIds) {
          if (linked.has(id)) seats.set(id, { index, point: metrics.project(seat.at) });
        }
      }
    }
    this.ties = ends.flatMap(link => {
      const from = seats.get(link.fromSessionId);
      const to = seats.get(link.toSessionId);
      if (!from || !to) return [];
      return [{ from: from.index, to: to.index, start: from.point, end: to.point }];
    });
    this.away = new Set(
      plans.flatMap(({ computerId }, index) =>
        computerById(snapshot, computerId)?.link === "online" ? [] : [index]
      )
    );
  }

  /** True for a computer that is not online. */
  isAway(index: number): boolean {
    return this.away.has(index);
  }

  /** The points of each line whose two ends stand in the world. */
  private lines(places: readonly Placed[]): readonly Line[] {
    const byIndex = new Map(places.map(place => [place.index, place]));
    return this.ties.flatMap(tie => {
      const [a, b] = [byIndex.get(tie.from), byIndex.get(tie.to)];
      return a && b ? [lineOf(tie, a.at, b.at)] : [];
    });
  }

  /** The ground around the online places and their lines. No other computer stands on it. */
  inside(places: readonly Placed[]): Shape | null {
    const online = places.filter(place => !this.isAway(place.index));
    if (online.length < 2) return null;
    const lines = this.lines(online).flatMap(line => line.points);
    const ground = outlineOf([...online.map(centerOf), ...lines]);
    return lines.length > 0 ? padded(ground, LINE_ROOM) : ground;
  }

  /** True when every computer that is not online stands outside the online ones. */
  isParted(places: readonly Placed[]): boolean {
    const inside = this.inside(places);
    if (!inside) return true;
    return places.every(({ index, foot, at }) => {
      if (!this.isAway(index)) return true;
      const { shape, left, right } = toBlock(blockedSteps(inside, foot.body));
      if (at.x <= left + EDGE || at.x >= right - EDGE) return true;
      const span = spanAt(shape, at.x);
      return span === null || at.y <= span[0] + EDGE || at.y >= span[1] - EDGE;
    });
  }

  /** What all the lines cover. Zero when each one leaves its place at once. */
  weight(places: readonly Placed[]): number {
    return this.lines(places).reduce((sum, line) => sum + weightOf(line, places), 0);
  }

  /** The same for one more place: what it adds at each point. */
  weightWith(lot: Lot, places: readonly Placed[]): (at: Point) => number {
    const lines = this.lines(places);
    const own = this.ties.flatMap(tie => {
      const other = places.find(
        ({ index }) =>
          (tie.from === lot.index && tie.to === index) ||
          (tie.to === lot.index && tie.from === index)
      );
      return other ? [{ tie, other }] : [];
    });
    return at => {
      const self = { ...lot, at };
      const all = [...places, self];
      let count = 0;
      for (const line of lines) count += weightOf(line, [self]);
      for (const { tie, other } of own) {
        const [from, to] = tie.from === lot.index ? [at, other.at] : [other.at, at];
        count += weightOf(lineOf(tie, from, to), all);
      }
      return count;
    };
  }

  /** The centers of the places that have a line to this one. */
  friends(index: number, places: readonly Placed[]): readonly Point[] {
    const ids = new Set(
      this.ties.flatMap(({ from, to }) => (from === index ? [to] : to === index ? [from] : []))
    );
    return places.flatMap(place => (ids.has(place.index) ? [centerOf(place)] : []));
  }
}
