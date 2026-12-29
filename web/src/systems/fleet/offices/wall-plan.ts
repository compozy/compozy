/**
 * What hangs on the two walls of an office and what stands along them. Both walls fill from the
 * back corner, so most things keep their place when the office grows.
 */
import type { PlacePlan } from "../contract";
import { floorArt, wallArt, type FloorItem, type WallItem } from "./art";
import { COMMON, type RoomCharacter } from "./character";
import { at, HALF_WIDTH, hashOf } from "./iso";
import { randomOf, shuffled } from "./random";
import {
  boxShape,
  wallShape,
  type Cover,
  type FloorBox,
  type Shape,
  type WallSide,
} from "./shapes";

/** A thing on the floor. A turned thing shows its other side: its picture is a mirror image. */
export interface Placed {
  name: FloorItem;
  /** Its back corner. Grid cells. */
  u: number;
  v: number;
  turned: boolean;
}

export interface WallThing {
  side: WallSide;
  from: number;
  to: number;
  /** World pixels from the floor to its lower side. */
  low: number;
  high: number;
  /** Absent: a window. */
  name?: WallItem;
}

export interface WallPlan {
  windows: readonly WallThing[];
  things: readonly WallThing[];
  door: WallThing | null;
  along: readonly Placed[];
}

const SIDES: readonly WallSide[] = ["left", "right"];
const WALL_GAP = 0.06;
/** Grid cells from the end of a wall to the door. */
const DOOR_END = 0.5;
/** The ways into the first piece along a wall, and between two pieces. Grid cells. */
const ALONG = { first: 0.35, step: 0.2, gap: 0.55, spread: 1.3, end: 0.3, every: 3 };
/** How many of the next pieces can take a place that is too small for the first one. */
const TRY = 6;
const HANG = { first: 0.3, step: 0.15, gap: 0.24, end: 0.25, middle: 62, top: 91 };
const WINDOW = { low: 31, high: 85 };
const WINDOW_WIDTH = { grid: 66, wide: 112, arch: 58, blind: 88, curtain: 84, round: 50 };

/** A wide window can also have this width. Grid cells. */
const NARROW = 1.45;
/** Even a sheet of paper is this high. World pixels. */
const LOWEST = 4;

const cells = (pixels: number) => pixels / HALF_WIDTH;

/** The space of a thing on the floor. */
export function placedBox({ name, u, v, turned }: Placed): FloorBox {
  const { foot, top } = floorArt(name);
  const [width, depth] = turned ? [foot.depth, foot.width] : [foot.width, foot.depth];
  return { u, v, width, depth, height: Math.max(top, LOWEST) };
}

/** World pixels: the top left corner of the picture of a thing on the floor. */
export function cornerOf({ name, u, v, turned }: Placed) {
  const { left, top, width } = floorArt(name);
  const { x, y } = at(u, v);
  return { x: turned ? x + left - width : x - left, y: y - top };
}

export const placedShape = (thing: Placed): Shape => boxShape(placedBox(thing));

function alongWall(name: FloorItem, side: WallSide, from: number): Placed {
  return side === "left"
    ? { name, u: WALL_GAP, v: from, turned: false }
    : { name, u: from, v: WALL_GAP, turned: true };
}

function findDoor(plan: PlacePlan, cover: Cover): WallThing | null {
  const start = hashOf(`${plan.computerId}:door`) % 2;
  const name: WallItem =
    hashOf(`${plan.computerId}:door-kind`) % 3 === 0 ? "w-door-glass" : "w-door";
  const { width, height } = wallArt(name).box;
  for (const side of [SIDES[start]!, SIDES[1 - start]!]) {
    const to = (side === "left" ? plan.depth : plan.width) - DOOR_END;
    const door = { side, from: to - cells(width), to, low: 0, high: height, name };
    if (cover.isClear(wallShape(door))) return door;
  }
  return null;
}

/** The floor in front of a door. */
function doorway({ side, from, to }: WallThing): Shape {
  const [length, reach] = [to - from, 1];
  return side === "left"
    ? boxShape({ u: 0, v: from, width: reach, depth: length, height: 2 })
    : boxShape({ u: from, v: 0, width: length, depth: reach, height: 2 });
}

/** Takes the first of the next names that fits. A name leaves the list for good. */
function takeFit<T>(names: T[], fits: (name: T) => boolean, depth = names.length): T | null {
  const index = names.slice(0, depth).findIndex(fits);
  return index < 0 ? null : names.splice(index, 1)[0]!;
}

const lengthOf = (plan: PlacePlan, side: WallSide) => (side === "left" ? plan.depth : plan.width);

/** The furniture along both walls. It adds what it covers to `cover`. */
function planAlong(plan: PlacePlan, character: RoomCharacter, cover: Cover): readonly Placed[] {
  const { computerId } = plan;
  const random = randomOf(`${computerId}:walls`);
  const own = new Set(character.along);
  const pieces = [
    ...shuffled(character.along, computerId),
    ...shuffled<FloorItem>(COMMON.along, computerId).filter(name => !own.has(name)),
  ];
  const along: Placed[] = [];
  for (const side of SIDES) {
    const end = lengthOf(plan, side) - ALONG.end;
    let left = Math.max(2, Math.round(end / ALONG.every));
    let from = ALONG.first + random() * ALONG.gap;
    while (left > 0 && from < end) {
      if (pieces.length < TRY) pieces.push(...shuffled(COMMON.again, `${computerId}:${from}`));
      const start = from;
      const fits = (name: FloorItem) =>
        start + floorArt(name).foot.depth <= end &&
        cover.isClear(placedShape(alongWall(name, side, start)));
      const name = takeFit(pieces, fits, TRY);
      if (!name) {
        from += ALONG.step;
        continue;
      }
      const placed = alongWall(name, side, start);
      along.push(placed);
      cover.add(placedShape(placed));
      from += floorArt(name).foot.depth + ALONG.gap + random() * ALONG.spread;
      left -= 1;
    }
  }
  return along;
}

/** The place of a thing on the wall: at the height of the eyes, or as high as it can go. */
function hang(
  name: WallItem,
  side: WallSide,
  from: number,
  fits: (thing: WallThing) => boolean
): WallThing | null {
  const { width, height } = wallArt(name).box;
  const top = HANG.top - height;
  const spots = [Math.min(HANG.middle - height / 2, top), top].map(low => ({
    side,
    name,
    from,
    to: from + cells(width),
    low,
    high: low + height,
  }));
  return spots.find(fits) ?? null;
}

/** Windows and things take turns. Where one does not fit, the other fills the wall. */
function planHanging(
  plan: PlacePlan,
  character: RoomCharacter,
  cover: Cover
): Pick<WallPlan, "windows" | "things"> {
  const { computerId } = plan;
  const own = new Set(character.wall);
  const others = (names: readonly WallItem[]) =>
    shuffled(names, computerId).filter(name => !own.has(name));
  const items = [...shuffled(character.wall, computerId)];
  const common = others(COMMON.wall);
  const filler = others(COMMON.filler);
  const wide = cells(WINDOW_WIDTH[character.window]);
  const windows: WallThing[] = [];
  const things: WallThing[] = [];
  for (const side of SIDES) {
    const end = lengthOf(plan, side) - HANG.end;
    const fits = (thing: WallThing) => thing.to <= end && cover.isClear(wallShape(thing));
    let windowNext = side === "right" || hashOf(`${computerId}:first`) % 2 === 0;
    let from = HANG.first;
    while (from < end) {
      const start = from;
      const take = (names: WallItem[]) => {
        const name = takeFit(names, option => hang(option, side, start, fits) !== null);
        return name && hang(name, side, start, fits);
      };
      const pane = [wide, Math.min(wide, NARROW)]
        .map((width): WallThing => ({ side, from: start, to: start + width, ...WINDOW }))
        .find(fits);
      const next =
        (windowNext ? pane : null) ?? take(items) ?? take(common) ?? pane ?? take(filler);
      if (!next) {
        from += HANG.step;
        continue;
      }
      (next.name ? things : windows).push(next);
      windowNext = Boolean(next.name);
      from = next.to + HANG.gap;
    }
  }
  return { windows, things };
}

/** Adds what stands on the floor to `cover`, for the things that come next. */
export function planWalls(plan: PlacePlan, character: RoomCharacter, cover: Cover): WallPlan {
  const door = findDoor(plan, cover);
  if (door) {
    cover.add(wallShape(door));
    cover.add(doorway(door));
  }
  const along = planAlong(plan, character, cover);
  return { ...planHanging(plan, character, cover), door, along };
}
