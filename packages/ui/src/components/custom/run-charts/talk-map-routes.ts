/** Pure routes of the talk map: right-angled links that leave each face side by side. */
import { keyOfPair } from "./talk-model";
import type { MapLayout, MapPoint, MapSpot } from "./talk-map-layout";
import type { TalkPair } from "./talk-types";

const CORNER_PX = 8;

interface MapPath {
  d: string;
  /** Middle of the link, for its count. */
  middle: MapPoint;
}

export interface MapRoute extends MapPath {
  /** The participant at the start of the path. */
  startId: string;
}

type Turn = "vertical-first" | "horizontal-first" | "vertical" | "horizontal";
type Side = "top" | "bottom" | "left" | "right";

interface Plan {
  key: string;
  fromId: string;
  toId: string;
  from: MapSpot;
  to: MapSpot;
  turn: Turn;
  fromShift: number;
  toShift: number;
}

interface Port {
  plan: Plan;
  end: "from" | "to";
  order: number;
}

function round(value: number): number {
  return Math.round(value * 10) / 10;
}

function cornerOf(from: MapPoint, to: MapPoint, turn: Turn): MapPoint {
  return turn === "vertical-first" ? { x: from.x, y: to.y } : { x: to.x, y: from.y };
}

/** Two straight parts with a round corner. The path starts at `from`. */
function routeBetween(from: MapPoint, to: MapPoint, turn: Turn): MapPath {
  const dx = to.x - from.x;
  const dy = to.y - from.y;
  const radius = Math.min(CORNER_PX, Math.abs(dx), Math.abs(dy));
  const begin = `M${round(from.x)} ${round(from.y)}`;
  const finish = `L${round(to.x)} ${round(to.y)}`;
  if (radius < 1) {
    return { d: `${begin}${finish}`, middle: { x: from.x + dx / 2, y: from.y + dy / 2 } };
  }
  const sx = Math.sign(dx);
  const sy = Math.sign(dy);
  const corner = cornerOf(from, to, turn);
  const vertical = turn === "vertical-first";
  const enter = vertical
    ? { x: corner.x, y: corner.y - sy * radius }
    : { x: corner.x - sx * radius, y: corner.y };
  const leave = vertical
    ? { x: corner.x + sx * radius, y: corner.y }
    : { x: corner.x, y: corner.y + sy * radius };
  const first = vertical ? Math.abs(dy) : Math.abs(dx);
  const second = vertical ? Math.abs(dx) : Math.abs(dy);
  const half = (first + second) / 2;
  const middle =
    half <= first
      ? {
          x: from.x + ((corner.x - from.x) * half) / first,
          y: from.y + ((corner.y - from.y) * half) / first,
        }
      : {
          x: corner.x + ((to.x - corner.x) * (half - first)) / second,
          y: corner.y + ((to.y - corner.y) * (half - first)) / second,
        };
  const bend = `L${round(enter.x)} ${round(enter.y)}Q${round(corner.x)} ${round(corner.y)} ${round(leave.x)} ${round(leave.y)}`;
  return { d: `${begin}${bend}${finish}`, middle };
}

/** Number of faces that a path crosses. */
function crossings(
  points: readonly MapPoint[],
  spots: ReadonlyMap<string, MapSpot>,
  skip: ReadonlySet<string>
): number {
  let count = 0;
  for (const [id, spot] of spots) {
    if (skip.has(id)) continue;
    const reach = spot.size / 2 + 6;
    for (let index = 1; index < points.length; index += 1) {
      const a = points[index - 1]!;
      const b = points[index]!;
      const insideX = Math.min(a.x, b.x) - reach < spot.x && spot.x < Math.max(a.x, b.x) + reach;
      const insideY = Math.min(a.y, b.y) - reach < spot.y && spot.y < Math.max(a.y, b.y) + reach;
      if (insideX && insideY) count += 1;
    }
  }
  return count;
}

function chooseTurn(from: MapSpot, to: MapSpot, layout: MapLayout, ids: ReadonlySet<string>): Turn {
  if (Math.abs(to.x - from.x) < 1) return "vertical";
  if (Math.abs(to.y - from.y) < 1) return "horizontal";
  const offset = from.x - layout.center.x;
  const outward = Math.abs(offset) < 1 || Math.sign(to.x - from.x) === Math.sign(offset);
  const sideways = from.ring !== 0 && (from.ring === to.ring || outward);
  const preferred: Turn = sideways ? "horizontal-first" : "vertical-first";
  const other: Turn = sideways ? "vertical-first" : "horizontal-first";
  const cost = (turn: Turn) => crossings([from, cornerOf(from, to, turn), to], layout.spots, ids);
  return cost(preferred) > cost(other) ? other : preferred;
}

function planPair(pair: TalkPair, layout: MapLayout): Plan | null {
  const a = layout.spots.get(pair.a);
  const b = layout.spots.get(pair.b);
  if (!a || !b) return null;
  const aFirst = a.ring < b.ring || (a.ring === b.ring && pair.a < pair.b);
  const [fromId, toId] = aFirst ? [pair.a, pair.b] : [pair.b, pair.a];
  const [from, to] = aFirst ? [a, b] : [b, a];
  const turn = chooseTurn(from, to, layout, new Set([fromId, toId]));
  return { key: keyOfPair(pair), fromId, toId, from, to, turn, fromShift: 0, toShift: 0 };
}

function sideOf(at: MapPoint, other: MapPoint, vertical: boolean): Side {
  if (vertical) return other.y > at.y ? "bottom" : "top";
  return other.x > at.x ? "right" : "left";
}

/** The side of each end. A link that turns sooner stands further out, so links of one side never cross. */
function portsOf(plans: readonly Plan[]): ReadonlyMap<string, Port[]> {
  const ports = new Map<string, Port[]>();
  const add = (id: string, side: Side, port: Port) => {
    const key = `${id}\n${side}`;
    ports.set(key, [...(ports.get(key) ?? []), port]);
  };
  for (const plan of plans) {
    const { from, to, turn } = plan;
    const straight = turn === "vertical" || turn === "horizontal";
    const fromVertical = turn === "vertical" || turn === "vertical-first";
    const toVertical = turn === "vertical" || turn === "horizontal-first";
    const dx = to.x - from.x;
    const dy = to.y - from.y;
    const first = Math.abs(fromVertical ? dy : dx);
    const second = Math.abs(fromVertical ? dx : dy);
    const fromSign = straight ? 0 : Math.sign(fromVertical ? dx : dy);
    const toSign = straight ? 0 : -Math.sign(toVertical ? dx : dy);
    add(plan.fromId, sideOf(from, to, fromVertical), {
      plan,
      end: "from",
      order: fromSign * (1e5 - first),
    });
    add(plan.toId, sideOf(to, from, toVertical), {
      plan,
      end: "to",
      order: toSign * (1e5 - second),
    });
  }
  return ports;
}

function spreadPorts(plans: readonly Plan[], gap: number) {
  for (const list of portsOf(plans).values()) {
    if (list.length < 2) continue;
    const { plan, end } = list[0]!;
    const step = Math.min(gap, (plan[end].size * 0.6) / (list.length - 1));
    list.sort((x, y) => x.order - y.order);
    list.forEach((port, index) => {
      const shift = (index - (list.length - 1) / 2) * step;
      if (port.end === "from") port.plan.fromShift = shift;
      else port.plan.toShift = shift;
    });
  }
}

function routePlan({ from, to, turn, fromShift, toShift }: Plan): MapPath {
  if (turn === "vertical") {
    const x = from.x + (fromShift || toShift);
    return routeBetween({ x, y: from.y }, { x, y: to.y }, turn);
  }
  if (turn === "horizontal") {
    const y = from.y + (fromShift || toShift);
    return routeBetween({ x: from.x, y }, { x: to.x, y }, turn);
  }
  if (turn === "vertical-first") {
    return routeBetween({ x: from.x + fromShift, y: from.y }, { x: to.x, y: to.y + toShift }, turn);
  }
  return routeBetween({ x: from.x, y: from.y + fromShift }, { x: to.x + toShift, y: to.y }, turn);
}

export function routePairs(
  pairs: readonly TalkPair[],
  layout: MapLayout
): ReadonlyMap<string, MapRoute> {
  const plans = pairs.flatMap(pair => planPair(pair, layout) ?? []);
  spreadPorts(plans, layout.narrow ? 6 : 8);
  return new Map(plans.map(plan => [plan.key, { ...routePlan(plan), startId: plan.fromId }]));
}
