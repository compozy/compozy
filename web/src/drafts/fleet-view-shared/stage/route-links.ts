/**
 * The way of each line between two places. A line tries many simple arcs, low and high, on both
 * sides, and takes the one that crosses the fewest characters, names, labels and other places. Lines
 * between the same two sessions run side by side. It reads only the world, not the camera, so a line
 * keeps its way while the owner moves the map.
 */
import { labelBox, roughWidth } from "../computers/label-box";
import type { FleetSnapshot, PlaceMetrics } from "../contract";
import { computerById, stateCounts } from "../data/selectors";
import { curveAt, type Curve, type Point } from "../layout/curve";
import type { PlaceLink } from "../layout/links";
import { holds, type Shape } from "../layout/convex";
import { bodyOf } from "../layout/footprint";
import type { Rect } from "./camera";
import { optionsFor } from "./card-plan";
import { grown, overlaps, scaled } from "./geometry";
import { CALM_ZOOM } from "./labels";
import { ARCS, arcOf, laneOf, reversed } from "./link-arcs";
import { MID_ZOOM } from "./readout";
import { figureRect, type ScenePlace, type SceneSeat } from "./scene";
import { trimCurve } from "./trim-curve";

/** Distance from the middle of a body to the ends of a line, in shares of its size. */
const LINK_START = 0.44;
const LINK_END = 0.62;
/** Free world pixels between a character, with its crown, and the ends of its lines. */
const END_AIR = 5;
const SAMPLES = 48;
/** What a line pays. A character costs more than any detour. */
const COST = {
  character: 14,
  dot: 1,
  name: 3,
  askName: 5,
  label: 6,
  place: 3,
  placeLength: 8,
  outside: 12,
  outsideLength: 40,
  shared: 5,
  card: 2,
  cardEnd: 14,
};
/** Screen pixels around the world that a line can use. The controls keep more room at the top. */
const MARGIN = { top: 46, side: 16 };
/** A phone shows the full width of a narrow world, so its sides have almost no room. */
const SIDE_SHARE = 0.012;
/** Free world pixels around a character. */
const AIR = 6;
/** Screen pixels between two lines of the same two sessions, at the zoom that shows the world. */
const LANE = 24;
/** Two lines closer than this share their way. Screen pixels at the zoom that shows the world. */
const SHARED = 22;
/** A usual map. The words keep their size on the screen, so their world size needs a zoom. */
const VIEW = { width: 1300, height: 720 };
const LETTER = 6.6;
const NAME = { height: 23, padding: 16, longest: 170 };
const LABEL_GAP = 8;
/** The first questions of a map open a card, and the lines keep a place for them. */
const MOST_CARDS = 3;
/** Samples at each end of a line that a card must not hide. */
const END_SAMPLES = 6;
const CELL = 160;

interface Obstacle {
  rect: Rect;
  cost: number;
  /** The seat that owns it. A line does not pay for the character at its own end. */
  seatId: string | null;
}

interface Ground {
  computerId: string;
  box: Rect;
  shape: Shape;
}

const keyOf = (x: number, y: number) => `${Math.floor(x / CELL)}:${Math.floor(y / CELL)}`;

function holdsPoint({ x, y, width, height }: Rect, point: Point): boolean {
  return point.x > x && point.x < x + width && point.y > y && point.y < y + height;
}

function nameRect(seat: SceneSeat, zoom: number): Rect {
  const width = Math.min(NAME.longest, seat.name.length * LETTER + NAME.padding) / zoom;
  return {
    x: seat.ground.x - width / 2,
    y: seat.nameTop,
    width,
    height: NAME.height / zoom,
  };
}

/**
 * The free places of each of the first question cards, the best one first. A line only has to leave
 * one of them free, because the card then opens there.
 */
function cardsOf(
  places: readonly ScenePlace[],
  obstacles: readonly Obstacle[],
  zoom: number,
  roof: number
): (readonly Rect[])[] {
  if (zoom < MID_ZOOM) return [];
  const asking = places.flatMap(({ seats }) =>
    seats.filter(({ session }) => session.state === "needs_you" && session.question)
  );
  return asking.slice(0, MOST_CARDS).map(seat =>
    optionsFor(seat, zoom, undefined).flatMap(option => {
      const card = scaled(option.rect, 1 / zoom);
      const free = card.y > -roof && obstacles.every(({ rect }) => !overlaps(card, rect));
      return free ? [card] : [];
    })
  );
}

/** What a line pays for the parts of it that a card hides. */
function hiddenCost(points: readonly Point[], card: Rect): number {
  let cost = 0;
  for (const [index, point] of points.entries()) {
    if (!holdsPoint(card, point)) continue;
    if (index < END_SAMPLES || index > SAMPLES - END_SAMPLES) return COST.cardEnd;
    cost = COST.card;
  }
  return cost;
}

/** Where the name of the computer usually stands. */
function labelRect(
  { plan, floor, artRise }: ScenePlace,
  zoom: number,
  snapshot: FleetSnapshot
): Rect[] {
  const computer = computerById(snapshot, plan.computerId);
  if (!computer) return [];
  const detail = zoom < MID_ZOOM ? "far" : "mid";
  const box = labelBox(computer, stateCounts(snapshot, computer.id), "full", detail, roughWidth);
  const [width, height] = [box.width / zoom, box.height / zoom];
  const y = floor.y - artRise - LABEL_GAP / zoom - height;
  return [{ x: floor.x + (floor.width - width) / 2, y, width, height }];
}

function obstaclesOf(
  places: readonly ScenePlace[],
  zoom: number,
  snapshot: FleetSnapshot
): readonly Obstacle[] {
  const far = zoom < MID_ZOOM;
  return places.flatMap(place => {
    const label = labelRect(place, zoom, snapshot);
    return [
      ...label.map(rect => ({ rect, cost: COST.label, seatId: null })),
      ...place.seats.flatMap(seat => {
        const asks = seat.session.state === "needs_you";
        const main = seat.seat.kind === "leader" && !seat.joined;
        const stands = !far || asks || main;
        const cost = stands ? COST.character : COST.dot;
        const figure = { rect: grown(figureRect(seat), AIR), cost, seatId: seat.id };
        const speaks = !far || asks || (main && zoom >= CALM_ZOOM);
        if (!speaks) return [figure];
        const name = { rect: nameRect(seat, zoom), cost: asks ? COST.askName : COST.name };
        return [figure, { ...name, seatId: null }];
      }),
    ];
  });
}

function indexOf(obstacles: readonly Obstacle[]): ReadonlyMap<string, readonly Obstacle[]> {
  const cells = new Map<string, Obstacle[]>();
  for (const obstacle of obstacles) {
    const { x, y, width, height } = obstacle.rect;
    for (let column = Math.floor(x / CELL); column <= Math.floor((x + width) / CELL); column += 1) {
      for (let row = Math.floor(y / CELL); row <= Math.floor((y + height) / CELL); row += 1) {
        const key = `${column}:${row}`;
        const list = cells.get(key);
        if (list) list.push(obstacle);
        else cells.set(key, [obstacle]);
      }
    }
  }
  return cells;
}

/** The points around a character where no line starts or ends. */
function bodyAround(seat: SceneSeat, middle: Point, share: number) {
  const box = grown(figureRect(seat), END_AIR);
  return (point: Point) =>
    holdsPoint(box, point) ||
    Math.hypot(point.x - middle.x, point.y - middle.y) < seat.size * share;
}

const pairOf = ({ fromSeatId, toSeatId }: PlaceLink) => [fromSeatId, toSeatId].sort().join("|");

export interface RouteInput {
  snapshot: FleetSnapshot;
  links: readonly PlaceLink[];
  places: readonly ScenePlace[];
  byId: ReadonlyMap<string, SceneSeat>;
  world: { width: number; height: number };
  metrics: PlaceMetrics;
}

export function routeLinks(input: RouteInput): readonly PlaceLink[] {
  const { snapshot, links, places, byId, world, metrics } = input;
  if (links.length === 0) return links;
  const zoom = Math.min(1, VIEW.width / world.width, VIEW.height / world.height);
  const obstacles = obstaclesOf(places, zoom, snapshot);
  const cells = indexOf(obstacles);
  const grounds: readonly Ground[] = places.map(({ plan, bounds }) => ({
    computerId: plan.computerId,
    box: bounds,
    shape: bodyOf(plan.width, plan.depth, metrics).map(({ x, y }) => ({
      x: x + plan.origin.x,
      y: y + plan.origin.y,
    })),
  }));
  const near = SHARED / zoom;
  const roof = MARGIN.top / zoom;
  let cards = cardsOf(places, obstacles, zoom, roof);
  const room = Math.min(MARGIN.side / zoom, world.width * SIDE_SHARE);
  /** Cells of the lines that already have a way. */
  const used = new Set<string>();
  const wayKey = ({ x, y }: Point) => `${Math.round(x / near)}:${Math.round(y / near)}`;

  const costOf = (points: readonly Point[], link: PlaceLink): number => {
    const met = new Set<Obstacle>();
    const crossed = new Set<string>();
    let [over, beyond, shared] = [0, 0, 0];
    for (const point of points) {
      for (const obstacle of cells.get(keyOf(point.x, point.y)) ?? []) {
        const { seatId } = obstacle;
        if (seatId !== null && (seatId === link.fromSeatId || seatId === link.toSeatId)) continue;
        if (holdsPoint(obstacle.rect, point)) met.add(obstacle);
      }
      for (const { computerId, box, shape } of grounds) {
        if (computerId === link.fromComputerId || computerId === link.toComputerId) continue;
        if (!holdsPoint(box, point) || !holds(shape, point)) continue;
        crossed.add(computerId);
        over += 1;
      }
      const { x, y } = point;
      const out = x < -room || y < -roof || x > world.width + room || y > world.height + room;
      if (out) beyond += 1;
      if (used.has(wayKey(point))) shared += 1;
    }
    const share = (count: number) => count / points.length;
    return (
      [...met].reduce((sum, { cost }) => sum + cost, 0) +
      crossed.size * COST.place +
      share(over) * COST.placeLength +
      (beyond > 0 ? COST.outside : 0) +
      share(beyond) * COST.outsideLength +
      share(shared) * COST.shared
    );
  };

  /** Lines that share one arc. Each one gets its own lane. */
  const pairs = new Map<string, PlaceLink[]>();
  for (const link of links) pairs.set(pairOf(link), [...(pairs.get(pairOf(link)) ?? []), link]);
  const routed = new Map<string, Curve>();
  for (const pair of pairs.values()) {
    const lead = pair[0]!;
    const [from, to] = [byId.get(lead.fromSeatId), byId.get(lead.toSeatId)];
    if (!from || !to) continue;
    const [start, , , end] = lead.points;
    const [near0, near1] = [bodyAround(from, start, LINK_START), bodyAround(to, end, LINK_START)];
    const [far0, far1] = [bodyAround(from, start, LINK_END), bodyAround(to, end, LINK_END)];
    let best: { curves: Curve[]; points: Point[][]; cost: number } | null = null;
    for (const shape of ARCS) {
      if (best && shape.cost >= best.cost) break;
      const arc = arcOf(start, end, shape);
      const curves = pair.map((link, index) => {
        const lane = laneOf(arc, ((index - (pair.length - 1) / 2) * LANE) / zoom);
        // A line that goes the other way has its arrow at the first session.
        return link.fromSeatId === from.id
          ? trimCurve(lane, near0, far1)
          : reversed(trimCurve(lane, far0, near1));
      });
      const points = curves.map(curve =>
        Array.from({ length: SAMPLES + 1 }, (_, index) => curveAt(curve, index / SAMPLES))
      );
      const met = Math.max(...points.map(line => costOf(line, lead)));
      const hiddenBy = (card: Rect) => Math.max(...points.map(line => hiddenCost(line, card)));
      let cost = shape.cost + met;
      for (const options of cards) {
        if (options.length === 0 || (best && cost >= best.cost)) continue;
        cost += Math.min(...options.map(hiddenBy));
      }
      if (!best || cost < best.cost) best = { curves, points, cost };
    }
    // The next lines can count only on the card places that this line leaves free.
    cards = cards.map(options => {
      const left = options.filter(card =>
        best!.points.every(line => hiddenCost(line, card) < COST.cardEnd)
      );
      return left.length > 0 ? left : options;
    });
    // The two ends belong to the characters, so only the open part counts as used.
    for (const point of best!.points.flatMap(line => line.slice(4, -4))) used.add(wayKey(point));
    pair.forEach((link, index) => routed.set(link.id, best!.curves[index]!));
  }
  return links.map(link => ({ ...link, points: routed.get(link.id) ?? link.points }));
}
