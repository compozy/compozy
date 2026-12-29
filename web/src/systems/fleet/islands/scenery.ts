/**
 * What stands on an island and in the water around it. One building is for the kind of computer.
 * The rest follows the subject of the island. The place of each thing comes from the id of the
 * computer, so an island keeps its character when sessions come and go.
 */
import type { FleetComputer, PlacePlan } from "../contract";
import { SPRITES, type SpriteName } from "./art";
import { clearingsOf, onLand, type Clearings } from "./clearings";
import { greensOf, HALF_HEIGHT, HALF_WIDTH, onGround, WATER_DROP, type Point } from "./geometry";
import { HOME_REACH } from "./home-reach";
import { LABEL_RISE } from "./label-zone";
import { spot, type Cape, type Land } from "./outline";
import { chance, pick } from "./random";
import { ISLET_BOX, rectOf, Room, type Prop, type Spot } from "./room";
import {
  biomeOf,
  buildingOf,
  BUILDINGS,
  THEMES,
  type Biome,
  type Group,
  type Theme,
} from "./themes";
import {
  beachOf,
  fishAt,
  isletOf,
  pierOf,
  rippleAt,
  sandOf,
  vinesOf,
  type Islet,
  type Pier,
} from "./waterside";

/** A cloud on the water beside the island of a cloud computer. */
export interface Cloud {
  at: Point;
  size: number;
}

export interface Scenery extends Clearings {
  biome: Biome;
  path: { kind: Theme["path"]; line: string };
  /** On land and on the beach. */
  props: readonly Prop[];
  /** In the water. */
  floating: readonly Prop[];
  sand: ReturnType<typeof sandOf>;
  pier: Pier;
  islets: readonly Islet[];
  fish: string;
  ripples: string;
  vines: string;
  petals: string;
  pebbles: string;
  clouds: readonly Cloud[];
}

const QUARTER = Math.PI / 2;
/** The two sides at the back, so the building hides nobody. */
const RIGHT_BACK = -QUARTER;
const LEFT_BACK = Math.PI;
const BUILDING_REACH = 1.9;
const BUILDING_ROOM = 0.95;
/** Things stand beside a building, not in front of it. */
const BUILDING_HIDDEN = 0.08;
const CLEARING_HIDDEN = 0.06;
/** Pixels from the middle of a building to its walls, for every kind. */
const BUILDING_HALF = 40;
/** The building stands past the middle of a back side, beside the first leader and not behind it. */
const BUILDING_LEAN = 0.34;

/** Grid cells of land for one more landmark, and for one more small scene. */
const CELLS_PER_LANDMARK = 70;
const CELLS_PER_SCENE = 48;
/** How many of each thing an island asks for, for each cell of its width and depth. */
const TREES = 0.95;
const LOW = 1.3;
const BEACH_THINGS = 0.34;
const SEA_THINGS = 0.26;
const PLANTS_PER_SEAT = 1.3;
const YOUNG = 0.72;
/** The largest islands stop here, so they stay cheap to move. */
const MOST_THINGS = 44;
/** Fence boards are this many grid cells apart. */
const FENCE_STEP = 1.47;
const FENCE_MOST = 4;
const FENCE_EDGE = 0.95;
/** Fewer free grid cells of water than this hold no rock with a tree. */
const ISLET_ROOM = 1.05;
const ISLET_REACH = 0.95;
const SIZE_PER_ISLET = 17;
/** Each next tree in the water is this much smaller, down to the least one. */
const ISLET_STEP = 0.2;
const ISLET_LEAST = 0.6;
const FISH = 3;
const PETALS = 0.2;
const PEBBLES = 0.5;

export interface Site {
  side: number;
  angle: number;
}

/** The two places for a building. Each computer has its own first one. */
export function sitesOf(computerId: string): readonly [Site, Site] {
  const right: Site = { side: RIGHT_BACK, angle: RIGHT_BACK + BUILDING_LEAN };
  const left: Site = { side: LEFT_BACK, angle: LEFT_BACK - BUILDING_LEAN };
  return chance(computerId, "building") < 0.5 ? [right, left] : [left, right];
}

export const capesOf = (site: Site): readonly Cape[] => [
  { angle: site.angle, reach: BUILDING_REACH },
];

function buildingAt(land: Land, { angle }: Site) {
  const { box, coast } = land.reach(angle);
  return land.at(angle, box + (coast - box) * 0.42);
}

/** A cabin in front of the building hides it, and the two roofs read as one. */
export function isBehindHome(plan: PlacePlan, land: Land, site: Site): boolean {
  const { u, v } = buildingAt(land, site);
  const { x, y } = onLand(u, v);
  return plan.seats.some(({ home, at }) => {
    if (!home) return false;
    const feet = onGround(at.u, at.v);
    return (
      feet.y > y &&
      feet.y - HOME_REACH.top < y &&
      feet.x - HOME_REACH.left < x + BUILDING_HALF &&
      feet.x + HOME_REACH.right > x - BUILDING_HALF
    );
  });
}

/** Pixels of art above the top corner of the floor, for every kind of computer. */
export function riseOf(land: Land, site: Site): number {
  const { u, v } = buildingAt(land, site);
  const { y } = onLand(u, v);
  const tops = Object.values(BUILDINGS).map(name => SPRITES[name].height * SPRITES[name].foot.y);
  return Math.max(LABEL_RISE, Math.max(...tops) - y);
}

/** The same things in an order that belongs to one computer. */
function shuffled<T>(items: readonly T[], id: string, name: string): T[] {
  return items
    .map((item, index) => ({ item, order: chance(id, name, index) }))
    .sort((a, b) => a.order - b.order)
    .map(({ item }) => item);
}

/** The tall and the wide things show from far away too. */
const isSmall = (sprite: SpriteName) => SPRITES[sprite].height < 74;

function placeGroup(room: Room, { main, near }: Group, key: string, loop?: Prop["loop"]) {
  const spot = room.place(main, {
    zones: ["shore"],
    key,
    loop,
    small: isSmall(main) && loop === undefined,
    apart: 0.1,
  });
  if (!spot) return null;
  near.forEach((sprite, index) =>
    room.place(sprite, {
      zones: ["shore"],
      key: `${key}:${index}`,
      small: true,
      beside: spot,
      loop: sprite === "campfire" ? "smoke" : undefined,
    })
  );
  return spot;
}

function placeFences(room: Room, { width, depth }: PlacePlan) {
  for (const sprite of ["fence", "fence-left"] as const) {
    const alongU = sprite === "fence";
    const isAtFront = ({ u, v, edge }: Spot) =>
      edge < FENCE_EDGE &&
      (alongU ? v / depth > 0.6 && v > u * 0.6 : u / width > 0.6 && u > v * 0.6);
    const first = room.place(sprite, {
      zones: ["shore"],
      key: "fence",
      small: true,
      score: place => (isAtFront(place) ? 2 : -2),
    });
    if (!first) continue;
    for (const step of [FENCE_STEP, -FENCE_STEP]) {
      for (let count = 1; count < FENCE_MOST; count += 1) {
        const move = step * count;
        const next = room.shoreAt(first.u + (alongU ? move : 0), first.v + (alongU ? 0 : move));
        if (!next || !room.fits(sprite, next)) break;
        room.put({ sprite, at: next.at, small: true }, next);
      }
    }
  }
}

/** From each place that people visit to the nearest green. The greens cover the ends. */
function pathOf(plan: PlacePlan, stops: readonly { u: number; v: number }[]): string {
  const greens = greensOf(plan).map(area => ({
    u: area.u + area.width / 2,
    v: area.v + area.depth / 2,
  }));
  const link = (from: { u: number; v: number }, others: readonly { u: number; v: number }[]) => {
    const [to] = [...others].sort(
      (a, b) => Math.hypot(a.u - from.u, a.v - from.v) - Math.hypot(b.u - from.u, b.v - from.v)
    );
    if (!to) return "";
    const [a, b] = [onLand(from.u, from.v), onLand(to.u, to.v)];
    const bend = (chance(plan.computerId, "path", Math.round(from.u * 10)) - 0.5) * 0.34;
    const middle = {
      x: (a.x + b.x) / 2 - (b.y - a.y) * bend,
      y: (a.y + b.y) / 2 + (b.x - a.x) * bend * 0.4,
    };
    return `M${spot(a)}Q${spot(middle)} ${spot(b)}`;
  };
  return [
    ...stops.map(stop => link(stop, greens)),
    ...greens.slice(1).map((green, index) => link(green, greens.slice(0, index + 1))),
  ].join("");
}

const dot = ({ x, y }: Point, rx: number, ry: number) =>
  `M${spot({ x: x - rx, y })}a${rx} ${ry} 0 1 0 ${rx * 2} 0a${rx} ${ry} 0 1 0 ${-rx * 2} 0Z`;
const petalsAt = ({ x, y }: Point) =>
  dot({ x, y }, 2.3, 1.9) +
  dot({ x: x + 9, y: y + 4 }, 1.9, 1.6) +
  dot({ x: x - 6, y: y + 6 }, 1.9, 1.6);
const pebblesAt = ({ x, y }: Point) =>
  dot({ x, y }, 3.2, 2.1) + dot({ x: x + 10, y: y + 3 }, 1.8, 1.3);

function placeWater(room: Room, plan: PlacePlan, theme: Theme, id: string) {
  const start = room.props.length;
  const size = plan.width + plan.depth;
  const islets: Islet[] = [];
  const far = ({ edge }: Spot) => (edge < -ISLET_ROOM ? 0 : -Infinity);
  for (let index = 0; index < 1 + Math.floor(size / SIZE_PER_ISLET); index += 1) {
    const full = Math.max(ISLET_LEAST, 1 - index * ISLET_STEP);
    const wish = {
      zones: ["sea"],
      key: `islet:${index}`,
      score: far,
      apart: 0.6,
      onIslet: true,
    } as const;
    const rock =
      room.place(theme.islet, { ...wish, size: full }) ??
      room.place(theme.islet, { ...wish, size: full * YOUNG });
    if (!rock) continue;
    const { x, y } = rock.at;
    islets.push(isletOf(rock.at, `${id}:${index}`));
    room.take(rock.u, rock.v, ISLET_REACH);
    const { half, top, bottom } = ISLET_BOX;
    room.block({ x: x - half, y: y - top, width: half * 2, height: top + bottom }, y);
  }
  const things = shuffled(theme.sea, id, "sea");
  const most = Math.max(3, Math.round(size * SEA_THINGS));
  for (let index = 0; index < most; index += 1) {
    const sprite = things[index % things.length]!;
    room.place(sprite, { zones: ["sea"], key: `sea:${index}`, small: isSmall(sprite), apart: 0.5 });
  }
  const floating = room.props.splice(start);
  let ripples = "";
  for (const { sprite, at } of floating) {
    if (sprite !== theme.islet) ripples += rippleAt(at, SPRITES[sprite].width * 0.48);
  }
  let fish = "";
  for (let index = 0; index < FISH; index += 1) {
    const spot = room.place("lilies", { zones: ["sea"], key: `fish:${index}`, apart: 0.4 });
    if (spot) fish += fishAt(spot.at, id);
  }
  room.props.splice(start);
  return { floating, islets, ripples, fish };
}

/** Trees, low things and plants on the land, and what lies on the beach. */
function plantIsland(room: Room, plan: PlacePlan, theme: Theme, id: string) {
  const size = plan.width + plan.depth;
  const toBack = ({ u, v, edge }: Spot) =>
    (1 - (u + v) / size) * 0.7 + (edge < FENCE_EDGE ? 0.35 : 0);
  for (let index = 0; index < Math.min(MOST_THINGS, size * TREES); index += 1) {
    const sprite = pick(theme.trees, id, "tree", index);
    const wish = { zones: ["shore"], key: `tree:${index}`, score: toBack } as const;
    // A young tree fits where a full one hides somebody.
    if (!room.place(sprite, wish)) room.place(sprite, { ...wish, size: YOUNG });
  }
  for (let index = 0; index < Math.min(MOST_THINGS, size * LOW); index += 1) {
    const sprite = pick(theme.low, id, "low", index);
    room.place(sprite, { zones: ["shore"], key: `low:${index}`, small: true });
  }
  for (
    let index = 0;
    index < Math.min(MOST_THINGS, 3 + plan.seats.length * PLANTS_PER_SEAT);
    index += 1
  ) {
    const sprite = pick(theme.plants, id, "plant", index);
    room.place(sprite, { zones: ["meadow"], key: `plant:${index}`, small: true, apart: 0.2 });
  }
  const things = shuffled(theme.beach.things, id, "beach");
  for (let index = 0; index < size * BEACH_THINGS; index += 1) {
    const sprite = things[index % things.length]!;
    room.place(sprite, {
      zones: ["beach"],
      key: `beach:${index}`,
      small: isSmall(sprite),
      apart: 0.2,
    });
  }
}

export function sceneryOf(
  computer: FleetComputer,
  plan: PlacePlan,
  land: Land,
  site: Site
): Scenery {
  const { id } = computer;
  const biome = biomeOf(computer);
  const theme = THEMES[biome];
  const cells = plan.width * plan.depth;
  const room = new Room(plan, land);

  const home = buildingAt(land, site);
  const building = { sprite: buildingOf(computer), at: onLand(home.u, home.v), small: false };
  room.put(building, home, BUILDING_HIDDEN);
  room.take(home.u, home.v, BUILDING_ROOM);

  const clearings = clearingsOf(plan, land, room, theme);
  const { ponds, stream } = clearings;
  const beach = beachOf(id, theme.beach.width, stream?.angle ?? null);
  const pier = pierOf(land, id, beach, stream?.angle ?? null);
  for (const { x, y } of pier.line) {
    room.block({ x: x - 30, y: y - 22, width: 60, height: 44 }, y);
  }
  room.take(pier.start.u, pier.start.v, 0.4);
  if (stream) {
    room.take(...stream.end, 0.45);
    const { x, y } = onLand(...stream.end);
    room.block({ x: x - 34, y, width: 68, height: 90 }, y);
  }
  room.openWater(beach);

  const stops = [home, pier.start];
  const landmarks = theme.landmarks.slice(0, 1 + Math.floor(cells / CELLS_PER_LANDMARK));
  landmarks.forEach((group, index) => {
    const spot = placeGroup(
      room,
      group,
      `landmark:${index}`,
      group.main === "windmill" ? "sails" : undefined
    );
    if (spot) stops.push(spot);
  });
  ponds.forEach(({ middle, reach: radius }, index) => {
    theme.bank.forEach((sprite, part) => {
      const angle = chance(id, "bank", index, part) * Math.PI * 2;
      const away = radius + 0.42;
      const bank = room.shoreAt(
        middle.u + Math.cos(angle) * away,
        middle.v + Math.sin(angle) * away
      );
      if (bank && room.fits(sprite, bank, -0.2)) {
        room.put({ sprite, at: bank.at, small: isSmall(sprite) }, bank);
      }
    });
    const life = theme.pondLife[index % Math.max(1, theme.pondLife.length)];
    if (life) {
      const at = onLand(middle.u - radius * 0.2, middle.v + radius * 0.2);
      room.props.push({ sprite: life, at, small: true });
    }
  });
  for (const { middle, reach } of [...ponds, ...clearings.fields]) {
    const { x, y } = onLand(middle.u, middle.v);
    const [wide, high] = [reach * HALF_WIDTH, reach * HALF_HEIGHT];
    const area = { x: x - wide, y: y - high, width: wide * 2, height: high * 2 };
    room.block(area, y + high, CLEARING_HIDDEN);
  }
  if (theme.fenced) placeFences(room, plan);
  shuffled(theme.scenes, id, "scenes")
    .slice(0, 1 + Math.floor(cells / CELLS_PER_SCENE))
    .forEach((group, index) => placeGroup(room, group, `scene:${index}`));

  plantIsland(room, plan, theme, id);

  const boat = onGround(pier.boat.u, pier.boat.v);
  const moored: Prop = {
    sprite: "boat",
    at: { x: boat.x, y: boat.y + WATER_DROP + 2 },
    small: true,
    loop: "bob",
  };
  room.block(rectOf("boat", moored.at), moored.at.y);
  const clouds: readonly Cloud[] =
    computer.device === "cloud"
      ? [
          { at: atSea(land, LEFT_BACK - 0.7, 0.15), size: 1 },
          { at: atSea(land, 0.45, 0.2), size: 0.72 },
          { at: atSea(land, RIGHT_BACK + 0.72, 0.1), size: 0.86 },
        ]
      : [];
  for (const { at, size: scale } of clouds) {
    room.block({ x: at.x - 64 * scale, y: at.y - 36, width: 128 * scale, height: 48 }, at.y);
  }
  const water = placeWater(room, plan, theme, id);
  return {
    ...clearings,
    ...water,
    biome,
    path: { kind: theme.path, line: pathOf(plan, stops) },
    props: room.props,
    floating: [moored, ...water.floating],
    sand: sandOf(land, beach),
    pier,
    vines: vinesOf(
      land,
      id,
      biome === "winter",
      angle => beach(angle) < 0.5 && Math.abs(angle - pier.angle) > 0.12
    ),
    petals: room.scatter(["meadow", "shore"], PETALS, 419).map(petalsAt).join(""),
    pebbles: room.scatter(["beach"], PEBBLES, 87).map(pebblesAt).join(""),
    clouds,
  };
}

/** On the water, some grid cells from the coast. */
function atSea(land: Land, angle: number, cells: number): Point {
  const { u, v } = land.at(angle, land.reach(angle).coast + cells);
  const { x, y } = onGround(u, v);
  return { x, y: y + WATER_DROP };
}
