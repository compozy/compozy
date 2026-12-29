/** What the widest free places of an island hold: ponds, fields, and the stream to the sea. */
import type { PlacePlan } from "../contract";
import {
  CLIFF,
  greensOf,
  HALF_HEIGHT,
  HALF_WIDTH,
  onGround,
  SHORE_DROP,
  type Point,
} from "./geometry";
import { closedPath, spot, type Land } from "./outline";
import { chance } from "./random";
import type { Room } from "./room";
import type { Theme } from "./themes";

export interface Pond {
  middle: { u: number; v: number };
  /** Grid cells from its middle to the bank. */
  reach: number;
  bank: string;
  water: string;
  deep: string;
  glint: string;
}

export interface Field {
  middle: { u: number; v: number };
  reach: number;
  soil: string;
  furrows: string;
  crops: string;
}

/** From a pond to the coast, and down the rock. */
export interface Stream {
  angle: number;
  /** The grid point where it leaves the land. */
  end: readonly [number, number];
  course: string;
  fall: string;
  streaks: string;
  splash: string;
}

export interface Clearings {
  ponds: readonly Pond[];
  fields: readonly Field[];
  stream: Stream | null;
}

/** Fewer free grid cells than this stay plain land. */
const POND_ROOM = 0.92;
const FIELD_ROOM = 1.05;
const MOST_ROOM = 2.1;
/** Land that stays around a pond, and its largest radius. Grid cells. */
const POND_BANK = 0.34;
const POND_MOST = 1.35;
/** Pixels of one grid cell of radius across and down the screen. */
const ACROSS = HALF_WIDTH * Math.SQRT2;
const DOWN = HALF_HEIGHT * Math.SQRT2;
const POND_POINTS = 28;
const POND_WAVE = 0.09;
const BANK_HEIGHT = 5;
/** Half of a field along `u` and `v`, in shares of the free room. */
const FIELD_HALF = { u: 0.86, v: 0.5 };
const FURROW = 0.24;
const CROP = 0.25;
/** Every angle at the front of an island, where the rock shows. */
const FALL_ANGLES = Array.from({ length: 13 }, (_, index) => -0.35 + index * 0.19);
const STREAM_PARTS = 8;
const STREAM_MOST = 4.2;
const FALL_HALF = 9;

export const onLand = (u: number, v: number): Point => {
  const { x, y } = onGround(u, v);
  return { x, y: y + SHORE_DROP };
};

function pondOf(u: number, v: number, room: number, seed: string): Pond {
  const radius = Math.min(POND_MOST, room - POND_BANK);
  const middle = onLand(u, v);
  const [a, b] = [chance(seed, "pond-a", u) * 6, chance(seed, "pond-b", u) * 6];
  const ring = (size: number, drop: number) =>
    Array.from({ length: POND_POINTS }, (_, index) => {
      const angle = (index / POND_POINTS) * Math.PI * 2;
      const wave = 1 + (Math.sin(angle * 2 + a) + Math.sin(angle * 3 + b)) * POND_WAVE;
      return {
        x: middle.x + Math.cos(angle) * radius * ACROSS * wave * size,
        y: middle.y + Math.sin(angle) * radius * DOWN * wave * size + drop,
      };
    });
  const long = radius * ACROSS * 0.3;
  const start = { x: middle.x - long * 1.4, y: middle.y - radius * DOWN * 0.12 };
  const next = { x: middle.x + long * 0.2, y: middle.y + radius * DOWN * 0.36 };
  return {
    middle: { u, v },
    reach: radius,
    bank: closedPath(ring(1.08, 0)),
    water: closedPath(ring(0.98, BANK_HEIGHT / 2)),
    deep: closedPath(ring(0.62, BANK_HEIGHT)),
    glint: `M${spot(start)}h${Math.round(long)}M${spot(next)}h${Math.round(long * 0.8)}`,
  };
}

function fieldOf(u: number, v: number, room: number): Field {
  const half = { u: room * FIELD_HALF.u, v: room * FIELD_HALF.v };
  const at = (du: number, dv: number) => onLand(u + du, v + dv);
  const soil = [at(-half.u, -half.v), at(half.u, -half.v), at(half.u, half.v), at(-half.u, half.v)];
  let [furrows, crops] = ["", ""];
  const rows = Math.floor((half.v * 2) / FURROW);
  for (let row = 0; row < rows; row += 1) {
    const dv = -half.v + ((row + 0.5) / rows) * half.v * 2;
    furrows += `M${spot(at(-half.u + 0.1, dv))}L${spot(at(half.u - 0.1, dv))}`;
    const count = Math.floor((half.u * 2 - 0.2) / CROP);
    for (let index = 0; index < count; index += 1) {
      const { x, y } = at(-half.u + 0.1 + (index + 0.5) * CROP, dv);
      crops += `M${spot({ x: x - 4, y: y - 6 })}q3 1 4 5q0-5 1-8q0 4 0 8q1-4 4-5`;
    }
  }
  return { middle: { u, v }, reach: half.u, soil: `M${soil.map(spot).join("L")}Z`, furrows, crops };
}

function streamOf(plan: PlacePlan, land: Land, pond: Pond, seed: string): Stream | null {
  const { u, v } = pond.middle;
  let best: { angle: number; length: number } | null = null;
  for (const angle of FALL_ANGLES) {
    const end = land.at(angle, land.reach(angle).coast);
    const length = Math.hypot(end.u - u, end.v - v);
    const isFree = Array.from({ length: STREAM_PARTS }, (_, part) => part / STREAM_PARTS).every(
      share => {
        const [pu, pv] = [u + (end.u - u) * share, v + (end.v - v) * share];
        return greensOf(plan).every(
          area =>
            pu < area.u - 0.35 ||
            pv < area.v - 0.35 ||
            pu > area.u + area.width + 0.35 ||
            pv > area.v + area.depth + 0.35
        );
      }
    );
    if (isFree && length < (best?.length ?? STREAM_MOST)) best = { angle, length };
  }
  if (!best) return null;
  const { angle } = best;
  const end = land.at(angle, land.reach(angle).coast + 0.02);
  const [from, to] = [onLand(u, v), onLand(end.u, end.v)];
  const bend = (chance(seed, "bend") - 0.5) * 46;
  const middle = { x: (from.x + to.x) / 2 + bend, y: (from.y + to.y) / 2 };
  const drop = CLIFF;
  const { x, y } = to;
  return {
    angle,
    end: [end.u, end.v],
    course: `M${spot(from)}Q${spot(middle)} ${spot({ x, y: y - 2 })}`,
    fall: `M${spot({ x: x - FALL_HALF, y: y - 6 })}Q${spot({ x, y: y - 1 })} ${spot({ x: x + FALL_HALF, y: y - 6 })}L${spot({ x: x + FALL_HALF + 2, y: y + drop })}Q${spot({ x, y: y + drop + 6 })} ${spot({ x: x - FALL_HALF - 2, y: y + drop })}Z`,
    streaks: `M${spot({ x: x - 5, y: y + 1 })}v${drop - 8}M${spot({ x: x + 0.5, y: y + 5 })}v${drop - 8}M${spot({ x: x + 5.5, y })}v${drop - 10}`,
    splash: `M${spot({ x: x - FALL_HALF - 9, y: y + drop + 2 })}q5-8 9-3q4-7 9-2q5-6 9 1q6-4 9 4q-18 9-36 0Z`,
  };
}

/** Fills the widest free places, and tells the room about them. */
export function clearingsOf(plan: PlacePlan, land: Land, room: Room, theme: Theme): Clearings {
  const seed = plan.computerId;
  const ponds: Pond[] = [];
  const fields: Field[] = [];
  for (const kind of theme.clearings) {
    const place = room.widest(kind === "pond" ? POND_ROOM : FIELD_ROOM, MOST_ROOM);
    if (!place) continue;
    const { u, v } = place;
    if (kind === "pond") {
      const pond = pondOf(u, v, place.room, seed);
      ponds.push(pond);
      room.take(u, v, pond.reach + 0.12);
    } else {
      fields.push(fieldOf(u, v, place.room));
      // Three circles along the rows cover the whole field.
      for (const share of [-0.62, 0, 0.62]) {
        room.take(u + share * place.room * FIELD_HALF.u, v, place.room * FIELD_HALF.v + 0.1);
      }
    }
  }
  const [first] = ponds;
  return { ponds, fields, stream: first ? streamOf(plan, land, first, seed) : null };
}
