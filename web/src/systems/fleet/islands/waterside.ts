/** Where an island meets the sea: beach, steps, pier, small rocks with a tree, and fish. */
import { CLIFF, onGround, SHORE_DROP, WATER_DROP, type Point } from "./geometry";
import { closedPath, spot, type Land } from "./outline";
import { chance } from "./random";
import { relief, type Relief } from "./relief";

/** Boards from the coast into the water. */
export interface Pier {
  angle: number;
  top: string;
  side: string;
  gaps: string;
  posts: string;
  /** Points along it, for the things that keep away. */
  line: readonly Point[];
  /** Grid points where it starts on the land, and where a boat lies. */
  start: { u: number; v: number };
  boat: { u: number; v: number };
}

export interface Islet {
  at: Point;
  relief: Relief;
  shallow: string;
  foam: string;
}

const QUARTER = Math.PI / 2;
const TURN = Math.PI * 2;
/** The front of an island, where the rock and the beach show. */
const FRONT_FADE = { from: -0.1, over: 0.7 };
/** Half of the opening in the beach for a stream, in radians. */
const STREAM_GAP = 0.22;

const ease = (value: number) => {
  const share = Math.min(1, Math.max(0, value));
  return share * share * (3 - 2 * share);
};
const between = (a: number, b: number) => Math.abs(((a - b + TURN * 1.5) % TURN) - Math.PI);

/** Grid cells of sand outside the coast, at each angle. Bays and capes of sand depend on the id. */
export function beachOf(seed: string, width: number, streamAngle: number | null) {
  const [a, b] = [chance(seed, "sand-a") * TURN, chance(seed, "sand-b") * TURN];
  return (angle: number) => {
    const front = ease((Math.cos(angle) + Math.sin(angle) - FRONT_FADE.from) / FRONT_FADE.over);
    const wave = 0.62 + Math.sin(angle * 3 + a) * 0.34 + Math.sin(angle * 7 + b) * 0.14;
    const open = streamAngle === null ? 1 : ease(between(angle, streamAngle) / STREAM_GAP - 0.4);
    return width * front * ease(wave) * open;
  };
}

/** The sand, the wet sand around it, and the two lines of foam in the water. */
export function sandOf(land: Land, beach: (angle: number) => number) {
  const edge = (more: number) => (angle: number) => {
    const width = beach(angle);
    return width > 0.04 ? width + more : -0.3;
  };
  return {
    foam: [
      closedPath(land.trace(WATER_DROP, angle => beach(angle) + 0.34)),
      closedPath(land.trace(WATER_DROP + 3, angle => beach(angle) + 0.78)),
    ] as const,
    wet: closedPath(land.trace(WATER_DROP + 2, edge(0.1))),
    sand: closedPath(land.trace(WATER_DROP - 3, edge(-0.03))),
    dry: closedPath(land.trace(WATER_DROP - 5, angle => beach(angle) * 0.62 - 0.12)),
  };
}

const BOARD = 0.27;
const PIER = { half: 0.27, length: { least: 0.95, more: 0.75 }, drop: WATER_DROP - 11, thick: 5 };
const STEPS = { count: 4, half: 0.21, length: 0.13, thick: 6 };
const PIER_LEAN = 0.32;

const corner = (u: number, v: number, drop: number): Point => {
  const { x, y } = onGround(u, v);
  return { x, y: y + drop };
};
const shape = (points: readonly Point[]) => `M${points.map(spot).join("L")}Z`;

interface Box {
  u: number;
  v: number;
  toU: number;
  toV: number;
}

/** A flat board that lies on the grid: its top and its two sides to the viewer. */
function slab({ u, v, toU, toV }: Box, drop: number, thick: number) {
  const [left, front, right] = [corner(u, toV, drop), corner(toU, toV, drop), corner(toU, v, drop)];
  const low = ({ x, y }: Point) => ({ x, y: y + thick });
  return {
    top: shape([corner(u, v, drop), right, front, left]),
    side: shape([left, front, right, low(right), low(front), low(left)]),
  };
}

export function pierOf(
  land: Land,
  seed: string,
  beach: (angle: number) => number,
  busy: number | null
): Pier {
  const first = chance(seed, "pier") < 0.5;
  const angles = [first, !first].map(alongU => ({
    alongU,
    angle: alongU
      ? (chance(seed, "pier-u") - 0.35) * PIER_LEAN * 2
      : QUARTER + (chance(seed, "pier-v") - 0.65) * PIER_LEAN * 2,
  }));
  const { alongU, angle } =
    angles.find(option => busy === null || between(option.angle, busy) > STREAM_GAP * 2) ??
    angles[0]!;
  const { u, v } = land.at(angle, land.reach(angle).coast - 0.05);
  /** A box from one distance off the coast to another, at both sides of the middle line. */
  const box = (from: number, to: number, half: number): Box =>
    alongU
      ? { u: u + from, toU: u + to, v: v - half, toV: v + half }
      : { u: u - half, toU: u + half, v: v + from, toV: v + to };
  const start = STEPS.count * STEPS.length;
  const end =
    start + beach(angle) * 0.7 + PIER.length.least + chance(seed, "pier-long") * PIER.length.more;
  let [top, side, gaps, posts] = ["", "", "", ""];
  for (let step = 0; step < STEPS.count; step += 1) {
    const drop = SHORE_DROP + ((PIER.drop - SHORE_DROP) * step) / STEPS.count;
    const part = slab(
      box(step * STEPS.length, (step + 1) * STEPS.length, STEPS.half),
      drop,
      STEPS.thick
    );
    // A lower step stands in front of the one before it.
    side += part.side;
    top += part.top;
  }
  const deck = slab(box(start, end, PIER.half), PIER.drop, PIER.thick);
  top += deck.top;
  side += deck.side;
  for (let at = start + BOARD; at < end - BOARD / 2; at += BOARD) {
    const { u: a, v: b, toU, toV } = box(at, at, PIER.half);
    gaps += `M${spot(corner(a, b, PIER.drop))}L${spot(corner(toU, toV, PIER.drop))}`;
  }
  for (const at of [start + 0.3, (start + end) / 2 + 0.15, end - 0.06]) {
    const { u: a, v: b, toU, toV } = box(at, at, PIER.half + 0.04);
    for (const post of [corner(a, b, PIER.drop), corner(toU, toV, PIER.drop)]) {
      posts += `M${spot({ x: post.x, y: post.y - 7 })}v${PIER.thick + 19}`;
    }
  }
  const line = [0.1, 0.5, 0.9, 1.3, 1.7, 2.1, 2.5, 2.9]
    .filter(at => at < end)
    .map(at => (alongU ? corner(u + at, v, PIER.drop) : corner(u, v + at, PIER.drop)));
  return {
    angle,
    top,
    side,
    gaps,
    posts,
    line,
    start: land.at(angle, land.reach(angle).coast - 0.2),
    boat: alongU ? { u: u + end - 0.55, v: v + 0.78 } : { u: u + 0.72, v: v + end - 0.5 },
  };
}

const ISLET = { width: 43, depth: 15, height: 11, points: 30, wave: 0.08, foam: 13 };

/** A small rock with grass. One tree stands on it. */
export function isletOf({ x, y }: Point, seed: string): Islet {
  const phase = chance(seed, "islet") * TURN;
  const ring = (grow: number, drop: number) =>
    Array.from({ length: ISLET.points }, (_, index) => {
      const angle = (index / ISLET.points) * TURN;
      const wave = 1 + (Math.sin(angle * 3 + phase) + Math.sin(angle * 5 + phase)) * ISLET.wave;
      return {
        x: x + Math.cos(angle) * (ISLET.width * wave + grow),
        y: y + Math.sin(angle) * (ISLET.depth * wave + grow * 0.55) + drop,
      };
    });
  return {
    at: { x, y },
    relief: relief(ring(0, 0), ring(0, ISLET.height), {
      seed: `${seed}:islet`,
      block: { min: 14, max: 30 },
      jag: 4,
      lip: 5,
    }),
    shallow: closedPath(ring(0, ISLET.height)),
    foam: closedPath(ring(ISLET.foam, ISLET.height)),
  };
}

const round = (value: number) => Math.round(value * 10) / 10;

/** Two or three fish under the surface. */
export function fishAt({ x, y }: Point, seed: string): string {
  const turn = chance(seed, "fish", Math.round(x)) < 0.5 ? 1 : -1;
  return [
    [0, 0, 1],
    [22, 9, 0.8],
    [-14, 15, 0.7],
  ]
    .map(([dx, dy, size]) => {
      const k = (value: number) => round(value * size! * turn);
      const rise = (value: number) => round(value * size!);
      return `M${round(x + dx! * turn)} ${round(y + dy!)}q${k(8)} ${rise(-7)} ${k(17)} 0l${k(6)} ${rise(-4)}l${k(-1)} ${rise(8)}l${k(-5)} ${rise(-4)}q${k(-9)} ${rise(7)} ${k(-17)} 0Z`;
    })
    .join("");
}

/** Lines of foam on two sides of a thing in the water. */
export function rippleAt({ x, y }: Point, half: number): string {
  const wide = round(half);
  const low = round(half * 0.34);
  return `M${round(x - wide)} ${round(y - 1)}q${round(wide * 0.2)} ${low} ${round(wide * 0.9)} ${low}M${round(x + wide * 0.35)} ${round(y + low * 0.9)}q${round(wide * 0.6)} ${round(-low * 0.1)} ${round(wide * 0.75)} ${round(-low * 0.9)}`;
}

/** Plants that hang down the rock. On a cold island it is ice. */
export function vinesOf(
  land: Land,
  seed: string,
  cold: boolean,
  isFree: (angle: number) => boolean
): string {
  let path = "";
  for (let angle = -0.5; angle < QUARTER + 0.5; angle += 0.05) {
    const key = Math.round(angle * 1000);
    if (chance(seed, "vine", key) > 0.4 || !isFree(angle)) continue;
    const { u, v } = land.at(angle, land.reach(angle).coast);
    const { x, y } = corner(u, v, SHORE_DROP + 3);
    const long = CLIFF * (0.25 + chance(seed, "vine-long", key) * 0.5);
    const bend = (chance(seed, "vine-bend", key) - 0.5) * 9;
    path += cold
      ? `M${spot({ x: x - 3, y })}h6l-3 ${round(long * 0.8)}ZM${spot({ x: x + 4, y })}h4l-2 ${round(long * 0.4)}Z`
      : `M${spot({ x, y })}q${round(bend)} ${round(long / 2)} 0 ${round(long)}`;
  }
  return path;
}
