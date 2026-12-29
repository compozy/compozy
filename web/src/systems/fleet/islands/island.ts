/** Everything an island draws, as paths and points. */
import type { FamilyPlan, FleetComputer, PlacePlan } from "../contract";
import {
  CLIFF,
  greensOf,
  HILL,
  MARGIN,
  onGround,
  SEAT_PITCH,
  SHORE_DROP,
  WATER_DROP,
  type Area,
  type Point,
} from "./geometry";
import { HOME_REACH } from "./home-reach";
import { Kept } from "./kept";
import { closedPath, Land, spot } from "./outline";
import { chance } from "./random";
import { relief, type Relief } from "./relief";
import {
  capesOf,
  isBehindHome,
  riseOf,
  sceneryOf,
  sitesOf,
  type Scenery,
  type Site,
} from "./scenery";

/** One step of a hill. */
export interface HillStep {
  relief: Relief;
  glow: string;
}

export interface Hill {
  id: string;
  /** Screen height of its foot, for the paint order. */
  y: number;
  steps: readonly HillStep[];
  shade: string;
}

export interface Meadow {
  id: string;
  y: number;
  relief: Relief;
  glow: string;
}

export interface Island {
  scenery: Scenery;
  shore: Relief;
  /** The dark line where the rock meets the water. */
  shallow: string;
  meadows: readonly Meadow[];
  hills: readonly Hill[];
  /** Where the grass is short because someone stands there. */
  trodden: string;
  tufts: string;
  wild: { patches: string; grass: string };
  waves: string;
}

/** The coast can pass the edge of the place by one cell. The room between two places has it. */
const SHORE = { corner: 2.4, pad: 0.15 - MARGIN, bulge: 1.95 };
const MEADOW = { corner: 1.5, pad: -0.12, bulge: 0.42 };
const HILL_LAND = { pad: 0, bulge: 0.34 };
/** Grid cells across the top of a hill, and across the wide step below it. */
const HILL_TOP = { size: 2.35, corner: 1.1, back: 0.05 };
const HILL_STEP = { size: 3.45, corner: 1.6, back: 0.22 };
/** A lower hill than this has no step. Levels. */
const STEP_FROM = 0.6;
const STEP_SHARE = 0.46;
/** Grid cells that the foot of a step is wider than its top. */
const HILL_SLOPE = 0.13;
/** Two areas this near on the grid touch. */
const NEAR = 0.01;
const TUFT_CHANCE = 0.42;
const TUFT_JITTER = 0.7;
/** Grid cells that grass stays away from the edge of a meadow. */
const TUFT_EDGE = 0.55;
const WILD_PITCH = 2.2;
const WILD_EDGE = 0.6;
/** Pixels of a patch for each free grid cell around it. */
const PATCH_ROOM = 56;
const PATCH_CHANCE = 0.42;
const WILD_GRASS_CHANCE = 0.5;

const down = (points: readonly Point[], drop: number) =>
  points.map(({ x, y }) => ({ x, y: y + drop }));

/** The same land, smaller and moved to the light. */
function glowOf(land: Land, drop: number, inset: number): string {
  return closedPath(land.trace(drop, -inset).map(({ x, y }) => ({ x: x - 3, y: y - 3 })));
}

function meadowOf(id: string, area: Area, seed: string): Meadow {
  const land = new Land({ area, seed, ...MEADOW });
  const top = land.trace();
  return {
    id,
    y: onGround(area.u + area.width, area.v + area.depth).y,
    relief: relief(top, down(top, SHORE_DROP), {
      seed,
      block: { min: 16, max: 40 },
      jag: 5,
      lip: 7,
    }),
    glow: glowOf(land, 0, 0.42),
  };
}

/** Homes side by side share one green. It has the id of the first one, so it stays the same. */
function rowsOf({ families, seats }: PlacePlan): readonly Pick<FamilyPlan, "id" | "area">[] {
  const homes = new Set(seats.flatMap(seat => (seat.home ? [seat.id] : [])));
  const greens: Pick<FamilyPlan, "id" | "area">[] = [];
  for (const { id, area, leaderSeatId, seatIds } of families) {
    const last = greens.at(-1);
    const isRow =
      last &&
      leaderSeatId !== null &&
      homes.has(leaderSeatId) &&
      seatIds.length === 1 &&
      last.area.depth === area.depth &&
      Math.abs(last.area.v - area.v) < NEAR &&
      Math.abs(last.area.u + last.area.width - area.u) < NEAR;
    if (!isRow) greens.push({ id, area });
    else {
      const width = last.area.width + area.width;
      greens[greens.length - 1] = { id: last.id, area: { ...last.area, width } };
    }
  }
  return greens;
}

function hillLand(u: number, v: number, seed: string, part: typeof HILL_TOP): Land {
  const { size, corner, back } = part;
  const start = size / 2 + back;
  const area = { u: u - start, v: v - start, width: size, depth: size };
  return new Land({ area, seed, corner, ...HILL_LAND });
}

function stepOf(land: Land, from: number, to: number, seed: string): HillStep {
  const foot = land.trace(-from * HILL, HILL_SLOPE);
  return {
    relief: relief(land.trace(-to * HILL), foot, {
      seed,
      block: { min: 20, max: 46 },
      jag: from > 0 ? 3 : 7,
      lip: 8,
    }),
    glow: glowOf(land, -to * HILL, 0.3),
  };
}

function hillOf(id: string, u: number, v: number, level: number, seed: string): Hill {
  const top = hillLand(u, v, seed, HILL_TOP);
  const wide = level >= STEP_FROM ? hillLand(u, v, `${seed}:step`, HILL_STEP) : null;
  const middle = wide ? level * STEP_SHARE : 0;
  return {
    id,
    y: onGround(u, v).y,
    shade: closedPath((wide ?? top).trace(5, HILL_SLOPE + 0.16)),
    steps: [
      ...(wide ? [stepOf(wide, 0, middle, `${seed}:step`)] : []),
      stepOf(top, middle, level, seed),
    ],
  };
}

function ellipse({ x, y }: Point, rx: number, ry: number): string {
  return `M${spot({ x: x - rx, y })}a${rx} ${ry} 0 1 0 ${rx * 2} 0a${rx} ${ry} 0 1 0 ${-rx * 2} 0Z`;
}

const blade = ({ x, y }: Point) =>
  `M${spot({ x: x - 5, y: y - 4 })}q2 1 3 4M${spot({ x, y: y - 8 })}q-.5 4 0 8M${spot({ x: x + 5, y: y - 5 })}q-2.5 1.5-3 5`;

/** Grass stands on the corners between the seats, where no name is. */
function tuftsOf(plan: PlacePlan): string {
  let path = "";
  for (const { area } of plan.families) {
    for (let col = 0; col <= Math.round(area.width / SEAT_PITCH); col += 0.5) {
      for (let row = 0; row <= Math.round(area.depth / SEAT_PITCH); row += 0.5) {
        const isSeat = col % 1 === 0.5 && row % 1 === 0.5;
        const u = area.u + col * SEAT_PITCH;
        const v = area.v + row * SEAT_PITCH;
        const key = [plan.computerId, Math.round(u * 10), Math.round(v * 10)] as const;
        if (isSeat || chance(...key, "tuft") > TUFT_CHANCE) continue;
        const inside = (at: number, start: number, size: number, axis: string) =>
          Math.min(
            start + size - TUFT_EDGE,
            Math.max(start + TUFT_EDGE, at + (chance(...key, axis) - 0.5) * TUFT_JITTER)
          );
        path += blade(
          onGround(inside(u, area.u, area.width, "u"), inside(v, area.v, area.depth, "v"))
        );
      }
    }
  }
  return path;
}

/** Soft patches and grass on the free land. A new meadow covers them and moves nothing. */
function wildOf(plan: PlacePlan, land: Land): { patches: string; grass: string } {
  let [patches, grass] = ["", ""];
  for (let col = 0; col < plan.width / WILD_PITCH; col += 1) {
    for (let row = 0; row < plan.depth / WILD_PITCH; row += 1) {
      const key = [plan.computerId, "wild", col, row] as const;
      const u = (col + 0.2 + chance(...key, "u") * 0.6) * WILD_PITCH;
      const v = (row + 0.2 + chance(...key, "v") * 0.6) * WILD_PITCH;
      const room = land.depthAt(u, v);
      if (room < WILD_EDGE) continue;
      const { x, y } = onGround(u, v);
      const at = { x, y: y + SHORE_DROP };
      const size = Math.min(34 + chance(...key, "size") * 46, room * PATCH_ROOM);
      if (chance(...key, "patch") < PATCH_CHANCE) patches += ellipse(at, size, size * 0.44);
      if (chance(...key, "grass") < WILD_GRASS_CHANCE) {
        grass += blade(at) + blade({ x: at.x + 17, y: at.y + 6 });
      }
    }
  }
  return { patches, grass };
}

const WAVES = 5;

function wavesOf(land: Land, seed: string): string {
  let path = "";
  for (let index = 0; index < WAVES; index += 1) {
    const angle = ((index + chance(seed, "sea", index) * 0.7) / WAVES) * Math.PI * 2;
    const { coast } = land.reach(angle);
    const { u, v } = land.at(angle, coast + 2.1 + chance(seed, "far", index) * 0.5);
    const { x, y } = onGround(u, v);
    const size = 11 + chance(seed, "long", index) * 9;
    path += `M${spot({ x: x - size, y: y + CLIFF })}q${size / 2} -5 ${size} 0t${size} 0`;
  }
  return path;
}

interface Ground {
  land: Land;
  site: Site;
}

const grounds = new Kept<Ground>();

/** The coast and the site of the building. They follow the size of the place and its homes. */
function landOf(plan: PlacePlan): Ground {
  const { computerId, width, depth, seats } = plan;
  const homes = seats.flatMap(({ home, at }) => (home ? [[at.u, at.v]] : []));
  return grounds.of(computerId, JSON.stringify([width, depth, homes]), () => makeLand(plan));
}

/** The building takes its other side only when a home stands in front of the first one. */
function makeLand(plan: PlacePlan): Ground {
  const { computerId, width, depth } = plan;
  const area: Area = { u: 0, v: 0, width, depth };
  const [first, other] = sitesOf(computerId);
  const withSite = (site: Site) =>
    new Land({ area, seed: computerId, ...SHORE, capes: capesOf(site) });
  const land = withSite(first);
  if (!isBehindHome(plan, land, first)) return { land, site: first };
  const second = withSite(other);
  return isBehindHome(plan, second, other) ? { land, site: first } : { land: second, site: other };
}

/** Pixels of art above the top corner of the floor. The label of the computer stands above it. */
export function artRise(plan: PlacePlan): number {
  const homes = plan.seats.flatMap(({ home, at }) =>
    home ? [HOME_REACH.top - onGround(at.u, at.v).y] : []
  );
  const { land, site } = landOf(plan);
  return Math.max(riseOf(land, site), ...homes);
}

const islands = new Kept<Island>();

/** The part of the data that the drawing shows. Titles, states and counts are not in it. */
function nameOf({ width, depth, families, seats }: PlacePlan, computer: FleetComputer): string {
  return JSON.stringify([
    computer.device ?? null,
    computer.link === "offline",
    width,
    depth,
    families.map(({ id, leaderSeatId, seatIds, area }) => [
      id,
      leaderSeatId,
      seatIds.length,
      area.u,
      area.v,
      area.width,
      area.depth,
    ]),
    seats.map(({ id, kind, at, home, parentSeatId }) => [
      id,
      kind,
      at.u,
      at.v,
      at.level,
      home === true,
      parentSeatId,
    ]),
  ]);
}

/** The same object until something in the drawing changes, so the land does not render again. */
export function islandOf(plan: PlacePlan, computer: FleetComputer): Island {
  return islands.of(plan.computerId, nameOf(plan, computer), () => buildIsland(plan, computer));
}

export function buildIsland(plan: PlacePlan, computer: FleetComputer): Island {
  const seed = plan.computerId;
  const { land, site } = landOf(plan);
  const shore = land.trace(SHORE_DROP);
  const scenery = sceneryOf(computer, plan, land, site);
  const meadows =
    plan.families.length > 0
      ? rowsOf(plan).map(family => meadowOf(family.id, family.area, `${seed}:${family.id}`))
      : greensOf(plan).map(area => meadowOf("empty", area, `${seed}:empty`));
  return {
    scenery,
    shore: relief(shore, down(shore, CLIFF), {
      seed,
      block: { min: 22, max: 58 },
      jag: 9,
      lip: 8,
    }),
    shallow: closedPath(land.trace(WATER_DROP - 2)),
    meadows: [...meadows].sort((a, b) => a.y - b.y),
    hills: plan.seats.flatMap(({ id, at, home }) =>
      at.level > 0 && !home ? [hillOf(id, at.u, at.v, at.level, `${seed}:${id}`)] : []
    ),
    trodden: plan.seats
      .flatMap(({ at, home }) =>
        at.level === 0 && !home ? [ellipse(onGround(at.u, at.v), 40, 19)] : []
      )
      .join(""),
    tufts: tuftsOf(plan),
    wild: wildOf(plan, land),
    waves: wavesOf(land, seed),
  };
}
