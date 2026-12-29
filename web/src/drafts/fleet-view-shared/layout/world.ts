/**
 * The places of every computer on one plane.
 *
 * Places fit into each other like tiles: a place can stand in the empty corner beside another one.
 * The world takes the shape of the view, so "fit all" shows it as large as it can. Computers that
 * send messages to each other stand near, and one that is not online stands outside the others.
 * This holds for a new plan. A place that exists keeps its ground, also when its link changes.
 *
 * How places stay where they are: a place with no free seat keeps the ground of one more strip of
 * seats beside it. With `previous`, a place keeps its origin and grows into that strip, so its
 * neighbors stay. Only when a place grows more than once and meets a neighbor, that neighbor takes
 * the nearest free spot.
 */
import { labelBox, roughWidth } from "../computers/label-box";
import type { FleetSnapshot, PlaceMetrics, PlacePlan, WorldPlan } from "../contract";
import { computerById, stateCounts } from "../data/selectors";
import { spanAt } from "./convex";
import type { Point } from "./curve";
import { crowdedBy, footprintOf, withLabel, type LabelSize } from "./footprint";
import { planPlace } from "./place";
import { twoLineSeats } from "./roster";
import { Ties } from "./ties";
import { extentOf, toBlock, Yard, type Extent, type Lot, type Placed } from "./yard";

const NO_GROUPS: ReadonlySet<string> = new Set();
/** Below this difference a position is equal. World pixels. */
const SAME = 0.01;
/** Screen pixels around "fit all" that the controls use. */
const AROUND = { across: 56, down: 124 };
/** A usual view. */
const USUAL_VIEW = 760;
/** The largest and the smallest zoom that a label is planned for. */
const LABEL_ZOOM = { min: 0.15, max: 1 };
/** How far the zoom can be from the guess before the labels need another plan. */
const LABEL_SLACK = { least: 0.95, most: 1.1 };
/** A usual world, in parts of the least one. */
const USUAL_HEIGHT = 1.4;
/** A smaller world has time for a second look at each draft. */
const FEW_PLACES = 8;
/** Heights to aim for, in parts of the least height that can hold the places. */
const TARGETS = { few: [1, 1.1, 1.2, 1.35], many: [1, 1.2] };
/** The part of the box of a place that the place covers. The rest is for its neighbors. */
const FILLED = 0.62;
/** What a longer side costs while the world is still inside the height that it aims for. */
const SIDE_COST = 0.1;
/** A near spot wins between equal ones. Near counts more for places that have a line between. */
const NEARNESS = { world: 0.05, friends: 0.1 };
/** What one line over a place costs, in parts of the height of the world. */
const CROSSING_COST = 0.15;

/** The height that a world of this extent needs in a view of this shape. */
function heightFor({ left, top, right, bottom }: Extent, aspect: number): number {
  return Math.max((right - left) / aspect, bottom - top);
}

/** What every step of a plan needs. */
interface Board {
  yard: Yard;
  ties: Ties;
  aspect: number;
}

function addTo(
  { yard, ties, aspect }: Board,
  lot: Lot,
  places: readonly Placed[],
  target: number,
  limit: Point | null = null
): Placed {
  if (places.length === 0) return { ...lot, at: { x: 0, y: 0 } };
  const now = extentOf(places);
  const { box, left: leftEnd } = lot.foot;
  const friends = ties.friends(lot.index, places);
  const middleOf = (all: readonly number[]) =>
    all.reduce((sum, value) => sum + value, 0) / all.length;
  const hub =
    friends.length > 0
      ? { x: middleOf(friends.map(({ x }) => x)), y: middleOf(friends.map(({ y }) => y)) }
      : { x: (now.left + now.right) / 2, y: (now.top + now.bottom) / 2 };
  const middle = { x: hub.x - box.x - box.width / 2, y: hub.y - box.y - box.height / 2 };
  const nearness = friends.length > 0 ? NEARNESS.friends : NEARNESS.world;
  const cost = (width: number, height: number, x: number, y: number) =>
    Math.max(width / aspect, height, target) +
    (width / aspect + height) * SIDE_COST +
    (Math.abs(x - middle.x) / aspect + Math.abs(y - middle.y)) * nearness;
  const widthAt = (x: number) =>
    Math.max(now.right, x + box.x + box.width) - Math.min(now.left, x + leftEnd);
  const heightAt = (y: number) =>
    Math.max(now.bottom, y + box.y + box.height) - Math.min(now.top, y + box.y);
  const least = now.bottom - now.top;
  const weightAt = places.length < FEW_PLACES ? ties.weightWith(lot, places) : null;
  const at = yard.spot(
    lot,
    places,
    ({ x, y }, lowest) => {
      const size = cost(widthAt(x), heightAt(y), x, y);
      if (!weightAt || size >= lowest) return size;
      return size + weightAt({ x, y }) * CROSSING_COST * Math.max(target, least);
    },
    x => cost(widthAt(x), least, x, middle.y),
    { limit, closed: ties.isAway(lot.index) ? ties.inside(places) : null }
  );
  return { ...lot, at };
}

interface Draft {
  places: readonly Placed[];
  /** The height of the world, and more for each line over a place that it does not belong to. */
  cost: number;
}

function draftOf(places: readonly Placed[], { ties, aspect }: Board): Draft {
  const height = heightFor(extentOf(places), aspect);
  return { places, cost: height * (1 + ties.weight(places) * CROSSING_COST) };
}

const lower = (a: Draft, b: Draft) => (b.cost < a.cost - SAME ? b : a);

/** Takes each place out and gives it the best spot in the finished world. */
function settled(start: Draft, board: Board): Draft {
  let draft = start;
  for (const place of start.places) {
    const others = draft.places.filter(other => other.index !== place.index);
    const next = draftOf([...others, addTo(board, place, others, 0)], board);
    if (board.ties.isParted(next.places)) draft = lower(draft, next);
  }
  return draft;
}

/** The least height of a world that holds the places without a gap. */
function leastHeight(lots: readonly Lot[], aspect: number): number {
  const area = lots.reduce((sum, { foot: { box } }) => sum + box.width * box.height, 0);
  const tallest = Math.max(0, ...lots.map(({ foot: { box } }) => box.height));
  return Math.max(tallest, Math.sqrt((area * FILLED) / aspect));
}

/** Packs the places for some target heights and keeps the best world. */
function freshPlaces(lots: readonly Lot[], board: Board): readonly Placed[] {
  if (lots.length === 0) return [];
  const area = ({ foot }: Lot) => foot.box.width * foot.box.height;
  const bySize = [...lots].sort((a, b) => area(b) - area(a));
  const least = leastHeight(lots, board.aspect);
  const isSmall = lots.length < FEW_PLACES;
  const orders = isSmall ? [bySize, lots, [...bySize].reverse()] : [bySize];
  // The online computers come first, and the others stand around them.
  const isAway = (lot: Lot) => Number(board.ties.isAway(lot.index));
  const drafts = orders.flatMap(order =>
    (isSmall ? TARGETS.few : TARGETS.many).map(target => {
      const places: Placed[] = [];
      for (const lot of [...order].sort((a, b) => isAway(a) - isAway(b))) {
        places.push(addTo(board, lot, places, least * target));
      }
      return draftOf(places, board);
    })
  );
  const improved = (draft: Draft) => settled(draft, board);
  const best = (isSmall ? drafts.map(improved) : [improved(drafts.reduce(lower))]).reduce(
    lower
  ).places;
  const { left, top } = extentOf(best);
  return best.map(place => ({
    ...place,
    at: { x: place.at.x - Math.floor(left), y: place.at.y - Math.floor(top) },
  }));
}

/** The zoom of "fit all" for a world of this height, for the labels. */
function labelZoom(height: number, viewHeight: number): number {
  const zoom = (viewHeight - AROUND.down) / Math.max(1, height);
  return Math.min(LABEL_ZOOM.max, Math.max(LABEL_ZOOM.min, zoom));
}

/** Keeps each known place. A neighbor steps aside only when a place that grew needs its ground. */
function keptPlaces(
  lots: readonly Lot[],
  previous: ReadonlyMap<string, PlacePlan>,
  gap: number,
  board: Board
): readonly Placed[] {
  const limitOf = ({ foot }: Lot): Point => ({ x: -foot.box.x, y: -foot.box.y });
  const grew = ({ plan }: Lot) => {
    const old = previous.get(plan.computerId)!;
    return Math.abs(plan.width - old.width) > SAME || Math.abs(plan.depth - old.depth) > SAME;
  };
  const known = lots.flatMap((lot): Placed[] => {
    if (!previous.has(lot.plan.computerId)) return [];
    const limit = limitOf(lot);
    const { x, y } = lot.plan.origin;
    return [{ ...lot, at: { x: Math.max(x, limit.x - SAME), y: Math.max(y, limit.y - SAME) } }];
  });
  const places: Placed[] = [];
  const aside: Placed[] = [];
  const meets = (lot: Placed) =>
    places.some(place => {
      const { shape, left, right } = toBlock(crowdedBy(place.foot, lot.foot, gap));
      const [x, y] = [lot.at.x - place.at.x, lot.at.y - place.at.y];
      if (x < left + SAME || x > right - SAME) return false;
      const span = spanAt(shape, x);
      return span !== null && y > span[0] + SAME && y < span[1] - SAME;
    });
  // A place that grew keeps its ground, unless another one grew into it first.
  for (const lot of [...known.filter(grew), ...known.filter(item => !grew(item))]) {
    (meets(lot) ? aside : places).push(lot);
  }
  for (const lot of aside) {
    const near = (at: Point) => Math.hypot(at.x - lot.at.x, at.y - lot.at.y);
    const least = (x: number) => Math.abs(x - lot.at.x);
    const limit = limitOf(lot);
    places.push({ ...lot, at: board.yard.spot(lot, places, near, least, { limit }) });
  }
  for (const lot of lots.filter(({ plan }) => !previous.has(plan.computerId))) {
    places.push(addTo(board, lot, places, 0, limitOf(lot)));
  }
  return places;
}

function toWorld(places: readonly Placed[]): WorldPlan {
  const { right, bottom } = extentOf(places);
  return {
    width: Math.max(0, right),
    height: Math.max(0, bottom),
    places: [...places]
      .sort((a, b) => a.index - b.index)
      .map(({ plan, foot: { box }, at }) => ({
        ...plan,
        origin: at,
        bounds: { ...box, x: at.x + box.x, y: at.y + box.y },
      })),
  };
}

export interface WorldView {
  /** The height of the map in screen pixels. */
  viewHeight?: number;
  /** World pixels of the art above the back corner of a floor. The label stands on it. */
  artRise?: (plan: PlacePlan) => number;
}

/**
 * Plans every place and the world around them.
 *
 * Pass the last plan as `previous` while the same fleet and the same style stay on the screen.
 * Leave it out for the first plan, for another style and to compact the world again. While a group
 * is open, keep passing the last plan that had no open group: the world then returns to it when
 * the group closes. A label keeps its size on the screen, so a low view needs more ground for it.
 */
export function planWorld(
  snapshot: FleetSnapshot,
  metrics: PlaceMetrics,
  viewportAspect: number,
  expandedGroupIds: ReadonlySet<string> = NO_GROUPS,
  previous: WorldPlan | null = null,
  { viewHeight = USUAL_VIEW, artRise }: WorldView = {}
): WorldPlan {
  const last = new Map(previous?.places.map(place => [place.computerId, place] as const));
  const plans = snapshot.computers.map(computer =>
    planPlace(computer, snapshot, metrics, expandedGroupIds, last.get(computer.id) ?? null)
  );
  // The controls around the map leave a free part that is wider than the view.
  const aspect = (viewportAspect * viewHeight - AROUND.across) / (viewHeight - AROUND.down);
  const lots = plans.map((plan, index): Lot => ({
    index,
    plan,
    foot: footprintOf(plan, metrics, twoLineSeats(snapshot, plan.computerId), artRise?.(plan)),
  }));
  const labels = plans.map(({ computerId }): LabelSize | null => {
    const computer = computerById(snapshot, computerId);
    if (!computer) return null;
    const counts = stateCounts(snapshot, computerId);
    return {
      far: labelBox(computer, counts, "full", "far", roughWidth),
      mid: labelBox(computer, counts, "full", "mid", roughWidth),
    };
  });
  const lotsAt = (zoom: number) =>
    lots.map(lot => ({ ...lot, foot: withLabel(lot.foot, labels[lot.index] ?? null, zoom) }));
  const ties = new Ties(plans, snapshot, metrics);
  // The blocked ground depends on the labels, and the labels on the zoom.
  const boardOf = (): Board => ({ yard: new Yard(lots.length, metrics.placeGap), ties, aspect });
  const known = plans.filter(plan => last.has(plan.computerId)).length;
  if (previous && known * 2 > plans.length) {
    const zoom = labelZoom(Math.max(previous.width / aspect, previous.height), viewHeight);
    return toWorld(keptPlaces(lotsAt(zoom), last, metrics.placeGap, boardOf()));
  }
  // The least world gives the labels a size. A world with other labels is planned again.
  const guess = labelZoom(leastHeight(lots, aspect) * USUAL_HEIGHT, viewHeight);
  const first = freshPlaces(lotsAt(guess), boardOf());
  const zoom = labelZoom(heightFor(extentOf(first), aspect), viewHeight);
  const share = zoom / guess;
  if (share > LABEL_SLACK.least && share < LABEL_SLACK.most) return toWorld(first);
  return toWorld(freshPlaces(lotsAt(zoom), boardOf()));
}
