/** Pure layout of the talk map: one node in the middle, active nodes near it, the others outside. */
import { keyOfPair } from "./talk-model";
import type { TalkNode, TalkNodeState, TalkPair } from "./talk-types";

const FULL_TURN = Math.PI * 2;
const NARROW_PX = 520;
/** From this number of nodes the faces are smaller and the map is taller. */
const DENSE_NODES = 14;
/** Length of the orbit that one node with its name needs. */
const NODE_ROOM_PX = { wide: 84, narrow: 58 };
const ELLIPSE_STEPS = 240;

export interface MapPoint {
  x: number;
  y: number;
}

/** 0 is the middle, 1 the inner orbit, 2 the outer orbit. */
export interface MapSpot extends MapPoint {
  ring: 0 | 1 | 2;
  size: number;
  /** The name stands above the face, because the links come from below. */
  labelAbove: boolean;
}

export interface MapLayout {
  width: number;
  height: number;
  narrow: boolean;
  center: MapPoint;
  spots: ReadonlyMap<string, MapSpot>;
}

const SIZES = {
  wide: [56, 46, 34],
  dense: [48, 36, 26],
  narrow: [42, 34, 26],
} as const;

const INNER_STATES: ReadonlySet<TalkNodeState> = new Set([
  "working",
  "waiting",
  "attention",
  "failed",
]);

function clampShare(share: number): number {
  return ((share % 1) + 1) % 1;
}

/** Circular mean of shares of a turn. */
function meanShare(shares: readonly number[]): number {
  let sin = 0;
  let cos = 0;
  for (const share of shares) {
    sin += Math.sin(share * FULL_TURN);
    cos += Math.cos(share * FULL_TURN);
  }
  return clampShare(Math.atan2(sin, cos) / FULL_TURN);
}

interface Orbit {
  length: number;
  /** Point at a share of the length, from the top and clockwise. */
  at: (share: number) => MapPoint;
}

function orbit(center: MapPoint, rx: number, ry: number): Orbit {
  const pointAt = (step: number): MapPoint => {
    const angle = -Math.PI / 2 + (step / ELLIPSE_STEPS) * FULL_TURN;
    return { x: center.x + rx * Math.cos(angle), y: center.y + ry * Math.sin(angle) };
  };
  const lengths = [0];
  let last = pointAt(0);
  for (let step = 1; step <= ELLIPSE_STEPS; step += 1) {
    const next = pointAt(step);
    lengths.push(lengths[step - 1]! + Math.hypot(next.x - last.x, next.y - last.y));
    last = next;
  }
  const length = lengths[ELLIPSE_STEPS] || 1;
  return {
    length,
    at: share => {
      const goal = clampShare(share) * length;
      let step = 1;
      while (step < ELLIPSE_STEPS && lengths[step]! < goal) step += 1;
      const before = lengths[step - 1]!;
      return pointAt(step - 1 + (goal - before) / (lengths[step]! - before || 1));
    },
  };
}

export function mapHeight(count: number, height: number): number {
  return count > DENSE_NODES ? Math.max(height, 720) : height;
}

function neighboursOf(pairs: readonly TalkPair[]): ReadonlyMap<string, readonly string[]> {
  const near = new Map<string, string[]>();
  const add = (id: string, other: string) => near.set(id, [...(near.get(id) ?? []), other]);
  for (const { a, b } of pairs) {
    add(a, b);
    add(b, a);
  }
  return near;
}

interface Rings {
  middle: TalkNode;
  inner: readonly TalkNode[];
  outer: readonly TalkNode[];
}

/** Active nodes stand inside while the inner orbit has room. The others stand outside. */
function ringsOf(nodes: readonly TalkNode[], room: number): Rings | null {
  const middle = nodes.find(node => node.center) ?? nodes[0];
  if (!middle) return null;
  const others = nodes.filter(node => node.id !== middle.id);
  const inner = others.filter(node => INNER_STATES.has(node.state)).slice(0, Math.max(3, room));
  const kept = new Set(inner.map(node => node.id));
  return { middle, inner, outer: others.filter(node => !kept.has(node.id)) };
}

/** Outer nodes share the orbit evenly, in the order of the inner nodes that they talk to. */
function outerShares(
  outer: readonly TalkNode[],
  innerShare: ReadonlyMap<string, number>,
  near: ReadonlyMap<string, readonly string[]>
): ReadonlyMap<string, number> {
  const wishes = outer.map((node, index) => {
    const shares = (near.get(node.id) ?? []).flatMap(id => innerShare.get(id) ?? []);
    const wish = shares.length > 0 ? meanShare(shares) : (index + 0.5) / outer.length;
    return { id: node.id, wish, index };
  });
  wishes.sort((x, y) => x.wish - y.wish || x.index - y.index);
  const offset = meanShare(wishes.map((item, index) => item.wish - index / wishes.length));
  return new Map(wishes.map((item, index) => [item.id, offset + index / wishes.length]));
}

/** An outer node almost in line with a neighbour moves into line, so its link has no small step. */
function alignOuter(
  spots: Map<string, MapSpot>,
  near: ReadonlyMap<string, readonly string[]>,
  room: MapPoint,
  reach: number
) {
  for (const [id, spot] of spots) {
    if (spot.ring !== 2) continue;
    const linked = (near.get(id) ?? []).flatMap(other => spots.get(other) ?? []);
    const target = linked.find(item => item.ring === 1) ?? linked.find(item => item.ring === 0);
    if (!target) continue;
    const clear = (point: MapPoint) =>
      [...spots].every(
        ([other, item]) =>
          other === id || Math.abs(item.x - point.x) > room.x || Math.abs(item.y - point.y) > room.y
      );
    const dx = Math.abs(spot.x - target.x);
    const dy = Math.abs(spot.y - target.y);
    if (dx < reach && clear({ x: target.x, y: spot.y })) spots.set(id, { ...spot, x: target.x });
    else if (dy < reach && clear({ x: spot.x, y: target.y })) {
      spots.set(id, { ...spot, y: target.y });
    }
  }
}

export function layoutMap(
  nodes: readonly TalkNode[],
  pairs: readonly TalkPair[],
  width: number,
  height: number
): MapLayout {
  const narrow = width < NARROW_PX;
  const sizes = narrow ? SIZES.narrow : nodes.length > DENSE_NODES ? SIZES.dense : SIZES.wide;
  const padX = sizes[2] / 2 + (narrow ? 28 : 48);
  const padY = sizes[2] / 2 + (narrow ? 36 : 44);
  const center = { x: width / 2, y: height / 2 };
  const rx = Math.max(40, width / 2 - padX);
  const ry = Math.max(40, height / 2 - padY);
  const outerOrbit = orbit(center, rx, ry);
  const innerOrbit = orbit(center, rx * 0.5, ry * (narrow ? 0.62 : 0.52));
  const room = Math.floor(innerOrbit.length / NODE_ROOM_PX[narrow ? "narrow" : "wide"]);
  const rings = ringsOf(nodes, room);
  const spots = new Map<string, MapSpot>();
  if (!rings) return { width, height, narrow, center, spots };

  const near = neighboursOf(pairs);
  spots.set(rings.middle.id, { ...center, ring: 0, size: sizes[0], labelAbove: false });
  const innerShare = new Map<string, number>();
  rings.inner.forEach((node, index) => {
    const share = rings.inner.length === 1 ? 0.5 : (index + 0.5) / rings.inner.length;
    const point = innerOrbit.at(share);
    innerShare.set(node.id, share);
    spots.set(node.id, {
      ...point,
      ring: 1,
      size: sizes[1],
      labelAbove: narrow && point.y < center.y - 1,
    });
  });
  for (const [id, share] of outerShares(rings.outer, innerShare, near)) {
    const point = outerOrbit.at(share);
    const labelAbove = point.y < center.y - ry * 0.45;
    spots.set(id, { ...point, ring: 2, size: sizes[2], labelAbove });
  }
  alignOuter(spots, near, narrow ? { x: 60, y: 64 } : { x: 92, y: 70 }, Math.min(64, width * 0.09));
  return { width, height, narrow, center, spots };
}

/** Pairs whose two ends are on the map. */
export function drawnPairs(
  pairs: readonly TalkPair[],
  nodes: readonly TalkNode[],
  limit: number
): TalkPair[] {
  const known = new Set(nodes.map(node => node.id));
  const seen = new Set<string>();
  return pairs
    .filter(pair => {
      const key = keyOfPair(pair);
      if (seen.has(key) || !known.has(pair.a) || !known.has(pair.b)) return false;
      seen.add(key);
      return true;
    })
    .slice(0, limit);
}

export type MapDirection = "up" | "down" | "left" | "right";

/** The nearest node in a direction, for the arrow keys. A node far off the axis counts as further away. */
export function nodeToward(
  layout: MapLayout,
  id: string,
  direction: MapDirection
): string | undefined {
  const from = layout.spots.get(id);
  if (!from) return undefined;
  let best: { id: string; cost: number } | undefined;
  for (const [other, spot] of layout.spots) {
    const dx = spot.x - from.x;
    const dy = spot.y - from.y;
    const sign = direction === "right" || direction === "down" ? 1 : -1;
    const horizontal = direction === "left" || direction === "right";
    const ahead = (horizontal ? dx : dy) * sign;
    if (other === id || ahead < 4) continue;
    const cost = ahead + Math.abs(horizontal ? dy : dx) * 2;
    if (!best || cost < best.cost) best = { id: other, cost };
  }
  return best?.id;
}
