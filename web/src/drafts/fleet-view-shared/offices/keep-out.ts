/**
 * The parts of an office that belong to its sessions: heads, desks, names, platforms, homes and
 * family lines. No scenery stands there.
 */
import type { PlacePlan, Seat } from "../contract";
import { curveAt, type Curve } from "../layout/curve";
import { at, LEVEL, PLATFORM, type Point } from "./iso";
import { boxShape, screenShape, type Shape } from "./shapes";

/** World pixels from the ground point of a seat. Names are wider than at 100 % zoom. */
const CHILD = {
  head: [-34, -94, 34, -36],
  desk: [-58, -42, 46, 28],
  name: [-90, 10, 90, 46],
} as const;
const LEADER = {
  head: [-54, -128, 54, -40],
  desk: [-70, -50, 62, 42],
  name: [-84, 20, 84, 58],
} as const;
const HOME = {
  head: [-56, -122, 56, -30],
  desk: [-80, -30, 50, 42],
  name: [-68, 18, 68, 60],
} as const;
const GROUP = { head: [-54, -76, 54, 20], desk: [-72, -36, 72, 42], name: [-80, 10, 80, 46] };

const HOME_HALF = 1.28;
const HOME_WALL = 36;
/** The steps beside a platform. Grid cells from the middle of the seat. */
const STEPS = { from: -0.8, depth: 1.1, reach: 1.1 };

type Edges = readonly number[];

function around({ x, y }: Point, [left, top, right, bottom]: Edges): Shape {
  return screenShape(x + left!, y + top!, x + right!, y + bottom!);
}

export function platformShapes({ u, v, level }: Seat["at"]): readonly Shape[] {
  const height = level * LEVEL;
  return [
    boxShape({
      u: u - PLATFORM,
      v: v - PLATFORM,
      width: PLATFORM * 2,
      depth: PLATFORM * 2,
      height,
    }),
    boxShape({
      u: u + PLATFORM,
      v: v + STEPS.from,
      width: STEPS.reach,
      depth: STEPS.depth,
      height: height / 2,
    }),
  ];
}

function seatShapes(seat: Seat): readonly Shape[] {
  const { u, v, level } = seat.at;
  const ground = at(u, v, level * LEVEL);
  const kind = seat.home
    ? HOME
    : seat.kind === "leader"
      ? LEADER
      : seat.kind === "group"
        ? GROUP
        : CHILD;
  const own = [around(ground, kind.head), around(ground, kind.desk), around(ground, kind.name)];
  if (seat.home) {
    const half = { u: u - HOME_HALF, v: v - HOME_HALF, width: HOME_HALF * 2, depth: HOME_HALF * 2 };
    return [...own, boxShape({ ...half, height: level * LEVEL + HOME_WALL })];
  }
  return level > 0 ? [...own, ...platformShapes(seat.at)] : own;
}

/** The way of a family line, near the curve that the stage draws. World pixels. */
const LINE = { half: 11, start: 14, spread: 0.16, limit: 20, beside: 58, side: 38, up: 42 };
const LINE_STEPS = 8;
const HEAD_TOP = 96;

function lineShapes(leader: Seat, child: Seat): readonly Shape[] {
  const from = at(leader.at.u, leader.at.v, leader.at.level * LEVEL);
  const to = at(child.at.u, child.at.v, child.at.level * LEVEL);
  const dx = to.x - from.x;
  const beside = Math.abs(dx) > LINE.beside;
  const start = {
    x: from.x + Math.min(LINE.limit, Math.max(-LINE.limit, dx * LINE.spread)),
    y: from.y + LINE.start,
  };
  const end = beside
    ? { x: to.x - Math.sign(dx) * LINE.side, y: to.y - LINE.up }
    : { x: to.x, y: to.y - HEAD_TOP };
  const fall = Math.max(LINE.start, (end.y - start.y) * 0.6);
  const curve: Curve = beside
    ? [
        start,
        { x: start.x + dx * 0.04, y: start.y + fall },
        { x: end.x - (end.x - start.x) * 0.5, y: end.y - fall * 0.35 },
        end,
      ]
    : [start, { x: start.x, y: start.y + fall }, { x: end.x, y: end.y - fall }, end];
  return Array.from({ length: LINE_STEPS }, (_, index) => {
    const { x, y } = curveAt(curve, index / (LINE_STEPS - 1));
    return screenShape(x - LINE.half, y - LINE.half, x + LINE.half, y + LINE.half);
  });
}

export function keepOut(plan: PlacePlan): readonly Shape[] {
  const byId = new Map(plan.seats.map(seat => [seat.id, seat]));
  return plan.seats.flatMap(seat => {
    const leader = seat.parentSeatId ? byId.get(seat.parentSeatId) : undefined;
    return leader ? [...seatShapes(seat), ...lineShapes(leader, seat)] : seatShapes(seat);
  });
}
