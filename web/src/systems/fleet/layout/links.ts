/**
 * Lines between seats, in world pixels. Each line tries a few bends and takes the one that passes
 * the fewest seats, so a line rarely crosses a character or a name.
 */
import type {
  FleetMessage,
  FleetSnapshot,
  PlaceMetrics,
  PlacePlan,
  Seat,
  WorldPlan,
} from "../contract";
import { messageLinks, originOf } from "../lib/selectors";
import { holds, type Shape } from "./convex";
import { curveAt, type Curve, type Point } from "./curve";
import { bodyOf } from "./footprint";

export interface SeatPlace {
  seat: Seat;
  plan: PlacePlan;
}

/** Pixels from the ground point of a seat to the start and the end of a line. */
export interface LinkOptions {
  from?: Point;
  to?: Point;
}

export interface FamilyLink {
  id: string;
  familyId: string;
  fromSeatId: string;
  toSeatId: string;
  points: Curve;
}

export interface PlaceLink {
  id: string;
  /** `message` is recent traffic. `parent` joins a session to its leader on another computer. */
  type: "message" | "parent";
  fromSeatId: string;
  toSeatId: string;
  fromComputerId: string;
  toComputerId: string;
  /** The sessions at the ends. They can sit inside a group seat. */
  fromSessionId: string;
  toSessionId: string;
  /** `started` for a `parent` line. */
  kind: FleetMessage["kind"];
  count: number;
  bothWays: boolean;
  /** Null for a `parent` line, which has no age. */
  ageSeconds: number | null;
  points: Curve;
}

interface Oval extends Point {
  rx: number;
  ry: number;
}

const NO_OFFSET: Point = { x: 0, y: 0 };
const SAMPLES = 14;
/** Part of the distance to the next seat that a character and its name fill. */
const SEAT_FILL = 0.45;
/** Sideways bends of a family line, in seat steps. */
const FAMILY_BENDS = [0, 0.5, -0.5, 1, -1, 1.5, -1.5];
const FAMILY_BEND_COST = 0.15;
/** How far a family line runs to the front before it turns, as a part of its length. */
const FAMILY_REACH = 0.5;
const SHORTEST_REACH = 0.2;
/** Height of the arc of a line between places, as a part of its length. Up comes first. */
const PLACE_BENDS = [0.2, 0.32, 0.12, -0.2, 0.45, -0.32, -0.12];
const PLACE_BEND_COST = 0.4;
const WIDEST_PLACE_BEND = Math.max(...PLACE_BENDS.map(Math.abs));
/** What one point of a line over the ground of another place costs. */
const TRESPASS_COST = 0.5;
const THIRD = 1 / 3;
/** A cubic handle needs this much more height than the arc that it makes. */
const HANDLE_LIFT = 4 / 3;

const add = (a: Point, b: Point, scale = 1): Point => ({
  x: a.x + b.x * scale,
  y: a.y + b.y * scale,
});

/** World pixels of the ground point of a seat. */
export function seatPoint(plan: PlacePlan, seat: Seat, metrics: PlaceMetrics): Point {
  return add(plan.origin, metrics.project(seat.at));
}

/** Finds the seat of any session, folded ones included. */
export function seatIndex(world: WorldPlan): ReadonlyMap<string, SeatPlace> {
  const index = new Map<string, SeatPlace>();
  for (const plan of world.places) {
    for (const seat of plan.seats) for (const id of seat.sessionIds) index.set(id, { seat, plan });
  }
  return index;
}

/** Screen pixels of one seat step, and the direction from a leader to its children. */
function screenStep(metrics: PlaceMetrics) {
  const { u, v } = metrics.seatPitch;
  const zero = metrics.project({ u: 0, v: 0, level: 0 });
  const alongU = metrics.project({ u, v: 0, level: 0 });
  const alongV = metrics.project({ u: 0, v, level: 0 });
  const ahead = metrics.project({ u, v, level: 0 });
  const front = { x: ahead.x - zero.x, y: ahead.y - zero.y };
  const length = Math.hypot(front.x, front.y) || 1;
  return {
    x: Math.max(Math.abs(alongU.x - zero.x), Math.abs(alongV.x - zero.x)),
    y: Math.max(Math.abs(alongU.y - zero.y), Math.abs(alongV.y - zero.y)),
    front: { x: front.x / length, y: front.y / length },
  };
}

type Step = ReturnType<typeof screenStep>;

function ovalsOf(plan: PlacePlan, metrics: PlaceMetrics, step: Step): Map<string, Oval> {
  const size = { rx: step.x * SEAT_FILL, ry: step.y * SEAT_FILL };
  return new Map(plan.seats.map(seat => [seat.id, { ...seatPoint(plan, seat, metrics), ...size }]));
}

/** How deep a curve goes into the ovals. Zero is a clear way. */
function crossing(curve: Curve, ovals: readonly Oval[]): number {
  let depth = 0;
  for (let index = 1; index < SAMPLES; index += 1) {
    const point = curveAt(curve, index / SAMPLES);
    for (const oval of ovals) {
      const dx = (point.x - oval.x) / oval.rx;
      const dy = (point.y - oval.y) / oval.ry;
      const near = dx * dx + dy * dy;
      if (near < 1) depth += 1 - near;
    }
  }
  return depth;
}

/** Points of a curve over places that are not at its ends. */
function trespass(curve: Curve, grounds: readonly Shape[]): number {
  let count = 0;
  for (let index = 1; index < SAMPLES; index += 1) {
    const point = curveAt(curve, index / SAMPLES);
    if (grounds.some(ground => holds(ground, point))) count += 1;
  }
  return count;
}

/** Points of a curve beyond the world, where the camera does not look. */
function outside(curve: Curve, world: WorldPlan): number {
  let count = 0;
  for (let index = 1; index < SAMPLES; index += 1) {
    const { x, y } = curveAt(curve, index / SAMPLES);
    if (x < 0 || y < 0 || x > world.width || y > world.height) count += 1;
  }
  return count;
}

/** The ovals that a curve between two points can reach with any of the bends. */
function within(from: Point, to: Point, ovals: Iterable<Oval>): Oval[] {
  const [left, right] = from.x < to.x ? [from.x, to.x] : [to.x, from.x];
  const [top, bottom] = from.y < to.y ? [from.y, to.y] : [to.y, from.y];
  // A handle leaves the straight line by this much at most, and the curve stays inside its handles.
  const reach = Math.hypot(right - left, bottom - top) * HANDLE_LIFT * WIDEST_PLACE_BEND;
  const near: Oval[] = [];
  for (const oval of ovals) {
    const isBeside = oval.x + oval.rx < left - reach || oval.x - oval.rx > right + reach;
    const isAbove = oval.y + oval.ry < top - reach || oval.y - oval.ry > bottom + reach;
    if (!isBeside && !isAbove) near.push(oval);
  }
  return near;
}

/** The curve with the lowest cost. The first bends are the preferred ones. */
function clearest(
  bends: readonly number[],
  draw: (bend: number) => Curve,
  crossingOf: (curve: Curve) => number,
  bendCost: number
): Curve {
  let best = draw(bends[0]!);
  let bestCost = Number.POSITIVE_INFINITY;
  for (const [index, bend] of bends.entries()) {
    const curve = draw(bend);
    const cost = crossingOf(curve) + index * bendCost;
    if (cost < bestCost) [best, bestCost] = [curve, cost];
    if (bestCost <= index * bendCost) break;
  }
  return best;
}

function familyCurve(from: Point, to: Point, step: Step, bend: number): Curve {
  const { front } = step;
  const span = { x: to.x - from.x, y: to.y - from.y };
  const ahead = span.x * front.x + span.y * front.y;
  const reach = Math.max(ahead * FAMILY_REACH, Math.hypot(span.x, span.y) * SHORTEST_REACH);
  const side = { x: front.y * step.x * bend, y: -front.x * step.x * bend };
  return [from, add(add(from, front, reach), side), add(add(to, front, -reach), side), to];
}

/** One line from each leader to each of its children and groups on the same computer. */
export function familyLinks(
  plan: PlacePlan,
  metrics: PlaceMetrics,
  options: LinkOptions = {}
): readonly FamilyLink[] {
  const step = screenStep(metrics);
  const ovals = ovalsOf(plan, metrics, step);
  return plan.seats.flatMap(seat => {
    const { parentSeatId } = seat;
    const start = parentSeatId === null ? undefined : ovals.get(parentSeatId);
    if (parentSeatId === null || !start) return [];
    const end = ovals.get(seat.id)!;
    const others = [...ovals.values()].filter(oval => oval !== start && oval !== end);
    const from = add(start, options.from ?? NO_OFFSET);
    const to = add(end, options.to ?? NO_OFFSET);
    const points = clearest(
      FAMILY_BENDS,
      bend => familyCurve(from, to, step, bend),
      curve => crossing(curve, others),
      FAMILY_BEND_COST
    );
    return [
      {
        id: `${parentSeatId}>${seat.id}`,
        familyId: seat.familyId,
        fromSeatId: parentSeatId,
        toSeatId: seat.id,
        points,
      },
    ];
  });
}

function placeCurve(from: Point, to: Point, bend: number): Curve {
  const span = { x: to.x - from.x, y: to.y - from.y };
  // The side that points up on the screen, for both directions of travel.
  const turn = span.x >= 0 ? 1 : -1;
  const up = { x: span.y * turn, y: -span.x * turn };
  const lift = bend * HANDLE_LIFT;
  return [
    from,
    add(add(from, span, THIRD), up, lift),
    add(add(from, span, 1 - THIRD), up, lift),
    to,
  ];
}

type LinkEnds = Omit<PlaceLink, "points" | "fromSeatId" | "toSeatId">;

/** Joins a child to its leader on another computer, unless a recent message already does. */
function parentEnds(snapshot: FleetSnapshot, drawn: readonly LinkEnds[]): readonly LinkEnds[] {
  const pair = (a: string, b: string) => [a, b].sort().join("|");
  const joined = new Set(drawn.map(link => pair(link.fromSessionId, link.toSessionId)));
  return snapshot.sessions.flatMap(session => {
    const origin = originOf(snapshot, session);
    if (origin.kind !== "elsewhere" || joined.has(pair(origin.parent.id, session.id))) return [];
    return [
      {
        id: `parent:${session.id}`,
        type: "parent" as const,
        fromComputerId: origin.parent.computerId,
        toComputerId: session.computerId,
        fromSessionId: origin.parent.id,
        toSessionId: session.id,
        kind: "started" as const,
        count: 1,
        bothWays: false,
        ageSeconds: null,
      },
    ];
  });
}

/** The ends of every line between two places: recent messages first, then leaders elsewhere. */
export function placeLinkEnds(snapshot: FleetSnapshot): readonly LinkEnds[] {
  const messages: readonly LinkEnds[] = messageLinks(snapshot).map(link => ({
    id: link.id,
    type: "message",
    fromComputerId: link.fromComputerId,
    toComputerId: link.toComputerId,
    fromSessionId: link.from,
    toSessionId: link.to,
    kind: link.kind,
    count: link.count,
    bothWays: link.bothWays,
    ageSeconds: link.ageSeconds,
  }));
  return [...messages, ...parentEnds(snapshot, messages)];
}

/** The line that a pair of points gets when nothing stands in its way. */
export function openCurve(from: Point, to: Point): Curve {
  return placeCurve(from, to, PLACE_BENDS[0]!);
}

/** Every line between two places: recent messages, and leaders of children on other computers. */
export function placeLinks(
  world: WorldPlan,
  snapshot: FleetSnapshot,
  metrics: PlaceMetrics,
  options: LinkOptions = {}
): readonly PlaceLink[] {
  const step = screenStep(metrics);
  const seats = seatIndex(world);
  const ovals = new Map(world.places.flatMap(plan => [...ovalsOf(plan, metrics, step)]));
  const grounds = world.places.map(({ computerId, width, depth, origin }) => ({
    computerId,
    shape: bodyOf(width, depth, metrics).map(point => add(point, origin)),
  }));
  // The middle of a line carries its envelope and its word, so two middles stay apart.
  const middles: Oval[] = [];
  return placeLinkEnds(snapshot).flatMap(link => {
    const start = seats.get(link.fromSessionId);
    const end = seats.get(link.toSessionId);
    if (!start || !end) return [];
    const from = add(seatPoint(start.plan, start.seat, metrics), options.from ?? NO_OFFSET);
    const to = add(seatPoint(end.plan, end.seat, metrics), options.to ?? NO_OFFSET);
    const own = [ovals.get(start.seat.id), ovals.get(end.seat.id)];
    const others = within(from, to, ovals.values()).filter(oval => !own.includes(oval));
    const inTheWay = [...others, ...middles];
    const elsewhere = grounds.flatMap(({ computerId: id, shape }) =>
      id === link.fromComputerId || id === link.toComputerId ? [] : [shape]
    );
    const points = clearest(
      PLACE_BENDS,
      bend => placeCurve(from, to, bend),
      curve =>
        crossing(curve, inTheWay) +
        outside(curve, world) +
        trespass(curve, elsewhere) * TRESPASS_COST,
      PLACE_BEND_COST
    );
    const middle = curveAt(points, 0.5);
    middles.push({ x: middle.x, y: middle.y, rx: step.x, ry: step.y });
    return [{ ...link, fromSeatId: start.seat.id, toSeatId: end.seat.id, points }];
  });
}
