/** Puts the zones on the free ground of a block: the subject of the city first, then the others. */
import type { PlacePlan } from "../contract";
import { onStreet, type Lot } from "./geometry";
import { PROP_BOXES } from "./prop-boxes";
import { share } from "./stable";
import {
  COMMON_NOOKS,
  COMMON_SQUARES,
  COMMON_STRIPS,
  themeOf,
  type HeroName,
  type NookName,
  type SquareName,
  type StripName,
} from "./themes";
import { blocksOf, boxAt, hides, meets, type Block } from "./view";
import { turnName, type Thing, type ZonePlan } from "./zone-kit";
import { NOOKS } from "./zones-nook";
import { SQUARES } from "./zones-square";
import { HEROES, STRIPS } from "./zones-wide";

export interface Zone extends Lot {
  key: string;
  plan: ZonePlan;
  turned: boolean;
  /** The things in grid units of the block. */
  things: readonly Thing[];
}

/** Grid units between two starts to try, from the curb, and from a wall. */
const STEP = 0.3;
const EDGE = 0.4;
const APART = 0.2;
const NEAR = 0.001;
/** The least part of a zone that no building hides. */
const SEEN = 0.6;
/** Points of a zone that the check reads on each side. */
const SAMPLES = [0.15, 0.5, 0.85];
const ORDER_SEED = 91;
const ROUNDS = 2;

interface Start extends Lot {
  seen: number;
}

const apart = (a: Lot, b: Lot, gap: number) =>
  a.u + a.width + gap <= b.u ||
  b.u + b.width + gap <= a.u ||
  a.v + a.depth + gap <= b.v ||
  b.v + b.depth + gap <= a.v;

/** Every free place for a rectangle of this size, the best seen and nearest to the front first. */
function startsFor(plan: PlacePlan, blocks: readonly Block[], width: number, depth: number) {
  const walls = blocks.map(({ u, v, half }) => ({
    u: u - half,
    v: v - half,
    width: half * 2,
    depth: half * 2,
  }));
  const starts: Start[] = [];
  // From the front curb back, and close to each wall, so a zone also finds a narrow place.
  const along = (side: "u" | "v", size: number, length: number) => {
    const last = length - EDGE - size;
    const steps = Array.from({ length: Math.max(0, Math.ceil((last - EDGE) / STEP)) }, (_, index) =>
      Math.max(EDGE, last - index * STEP)
    );
    const sides = walls.flatMap(wall => [
      wall[side] - APART - size,
      wall[side] + wall.width + APART,
    ]);
    return [...steps, ...sides, last].filter(at => at >= EDGE - NEAR && at <= last + NEAR);
  };
  const rows = along("v", depth, plan.depth);
  for (const u of along("u", width, plan.width)) {
    for (const v of rows) {
      const lot = { u, v, width, depth };
      if (!walls.every(wall => apart(lot, wall, APART - NEAR))) continue;
      const points = SAMPLES.flatMap(a => SAMPLES.map(b => onStreet(u + width * a, v + depth * b)));
      const open = points.filter(point => !blocks.some(block => hides(block, point))).length;
      const seen = open / points.length;
      if (seen >= SEEN) starts.push({ ...lot, seen });
    }
  }
  return starts.toSorted((a, b) => b.seen - a.seen || b.u + b.v - a.u - a.v);
}

function thingsAt(zone: ZonePlan, { u, v }: Lot, turned: boolean): readonly Thing[] {
  return zone.things.map(item =>
    turned
      ? { ...item, name: turnName(item.name), u: u + item.v, v: v + item.u }
      : { ...item, u: u + item.u, v: v + item.v }
  );
}

/** A landmark never covers a character or a name. */
const isClear = (things: readonly Thing[], blocks: readonly Block[]) =>
  things
    .filter(item => item.main)
    .every(({ name, u, v, up = 0 }) => {
      const box = boxAt(onStreet(u, v, up), PROP_BOXES[name]);
      return blocks.every(({ body, name: label }) => !meets(box, body) && !meets(box, label));
    });

const cache = new WeakMap<PlacePlan, readonly Zone[]>();

export function zonesOf(plan: PlacePlan): readonly Zone[] {
  const known = cache.get(plan);
  if (known) return known;
  const blocks = blocksOf(plan);
  const theme = themeOf(plan.computerId);
  const zones: Zone[] = [];
  const starts = new Map<string, readonly Start[]>();
  const freeFor = (width: number, depth: number) => {
    const key = `${width}:${depth}`;
    const list = starts.get(key) ?? startsFor(plan, blocks, width, depth);
    starts.set(key, list);
    return list.filter(lot => zones.every(zone => apart(lot, zone, APART)));
  };
  const used = new Set<string>();
  const place = (name: string, zone: ZonePlan): boolean => {
    const { width, depth } = zone;
    const isTaken = zone.things.some(
      item => item.main && !item.name.startsWith("tree-") && used.has(item.name)
    );
    if (isTaken) return false;
    const first = share(`${plan.computerId}:${name}`, ORDER_SEED) < 0.5;
    for (const turned of [first, !first]) {
      const free = turned ? freeFor(depth, width) : freeFor(width, depth);
      for (const lot of free) {
        const things = thingsAt(zone, lot, turned);
        if (!isClear(things, blocks)) continue;
        for (const item of zone.things) used.add(item.name);
        zones.push({ ...lot, key: `${name}:${zones.length}`, plan: zone, turned, things });
        return true;
      }
    }
    return false;
  };
  /** The own zones keep their order, and the common ones have another order in each city. */
  const listOf = <T extends string>(own: readonly T[], common: readonly T[]): readonly T[] => {
    const known = new Set(own);
    return [
      ...own,
      ...common
        .filter(name => !known.has(name))
        .toSorted(
          (a, b) =>
            share(`${plan.computerId}:${a}`, ORDER_SEED) -
            share(`${plan.computerId}:${b}`, ORDER_SEED)
        ),
    ];
  };
  const hero: HeroName = theme.hero;
  place(hero, HEROES[hero]);
  const squares: readonly SquareName[] = listOf(theme.squares, COMMON_SQUARES);
  const { width: side } = SQUARES.pond;
  // A very large city starts the list again when it has more room than subjects.
  for (let round = 0; round < ROUNDS; round += 1) {
    if (round > 0) used.clear();
    for (const name of squares) {
      if (freeFor(side, side).length === 0) break;
      place(name, SQUARES[name]);
    }
  }
  const strips: readonly StripName[] = listOf(theme.strips, COMMON_STRIPS);
  for (const name of strips) place(name, STRIPS[name]);
  const nooks: readonly NookName[] = listOf(theme.nooks, COMMON_NOOKS);
  for (const name of nooks) place(name, NOOKS[name]);
  cache.set(plan, zones);
  return zones;
}
