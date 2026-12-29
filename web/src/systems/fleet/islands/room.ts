/**
 * The free room of an island. Every object asks it for a spot. It keeps the names, the heads, the
 * family lines, the homes and the labels of the computers clear, and it keeps two objects apart.
 */
import type { PlacePlan } from "../contract";
import { holds, type Shape } from "../layout/convex";
import type { Rect } from "../stage/camera";
import { SAILS_HUB, SPRITES, type SpriteName } from "./art";
import {
  greensOf,
  HALF_HEIGHT,
  HALF_WIDTH,
  metrics,
  onGround,
  project,
  SHORE_DROP,
  WATER_DROP,
  type Area,
  type Point,
} from "./geometry";
import { HOME_REACH } from "./home-reach";
import { isTreeOrRock, looseGround } from "./label-zone";
import type { Land } from "./outline";
import { chance } from "./random";

const ZONES = ["meadow", "shore", "beach", "sea"] as const;
export type Zone = (typeof ZONES)[number];

export interface Spot {
  u: number;
  v: number;
  at: Point;
  zone: Zone;
  /** Grid cells to the coast. Below zero it is in the water. */
  edge: number;
  roll: number;
}

export interface Prop {
  sprite: SpriteName;
  at: Point;
  /** Shows only from near. */
  small: boolean;
  /** Share of its full size. Absent: full. */
  size?: number;
  /** A quiet movement. */
  loop?: "smoke" | "sails" | "bob";
}

export interface Wish {
  zones: readonly Zone[];
  /** Names the wish, so two wishes for the same sprite get different spots. */
  key: string;
  small?: boolean;
  size?: number;
  loop?: Prop["loop"];
  /** More than zero attracts, less than zero repels. The chance adds up to one. */
  score?: (spot: Spot) => number;
  /** Stands beside this grid point. */
  beside?: { u: number; v: number };
  /** Free grid cells around it, in addition to its own size. */
  apart?: number;
  /** Stands in the water on a rock of its own. */
  onIslet?: boolean;
}

interface Block {
  rect: Rect;
  /** Screen height of its foot. */
  y: number;
  /** How much of it a thing in front can hide, and how much of a thing it can hide. */
  hides: number;
}

/** Grid cells between two spots, and how far a spot moves from its place in the grid. */
const PITCH = 0.55;
const JITTER = 0.7;
/** Spots outside the grid of the place, for the capes and the beach. */
const OUTSIDE = 5;
/** The rock and the beach show from here to the front corner. */
const FRONT_LEAST = 0.15;
const SEA_PITCH = 52;
/** Land that objects keep free. Grid cells. */
const COAST_ROOM = 0.24;
const MEADOW_FRONT = 0.42;
const MEADOW_INSIDE = 0.3;
const HILL_REACH = 1.98;
const BEACH_BACK = 0.24;
const BEACH_FRONT = 0.2;
const SEA_ROOM = 0.35;
/** Pixels of a character and its name, from the point between its feet. */
const BODY = { leader: { half: 46, top: 122 }, child: { half: 40, top: 100 } };
const NAME = { half: 66, top: 8, height: 34 };
const LINE_PARTS = 7;
const LINE_HALF = 9;
const LINE_END = 52;
/** The part of a drawing around its middle that counts when it covers another one. */
const PAINT = 0.8;
/** How much of a thing another one can hide. */
const HIDDEN = 0.3;
/** Nothing can touch a name, a head, a line or a home. */
const CLEAR = 0;
/** Side of a square that groups the blocks near to each other. Pixels. */
const SQUARE = 160;
/** Grid cells of land for each pixel of width. */
const CELLS_PER_PIXEL = 1 / 150;
const MOST_REACH = 0.62;
const TREE_REACH = 0.36;
/** Nothing is smaller than this. */
const LEAST_REACH = 0.12;
/** Things up to this size can stand near the edge. */
const LOW_REACH = 0.34;
const BESIDE = 1.05;
const BESIDE_WEIGHT = 1.6;
const BESIDE_MOST = 2;
/** Pixels around the foot of a tree that its rock in the water uses. */
export const ISLET_BOX = { half: 58, top: 24, bottom: 32 };

const overlap = (a: Rect, b: Rect) =>
  Math.max(0, Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x)) *
  Math.max(0, Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y));

export function rectOf(sprite: SpriteName, at: Point, size = 1, paint = PAINT): Rect {
  const { width, height, foot } = SPRITES[sprite];
  const cut = (1 - paint) / 2;
  return {
    x: at.x - width * (foot.x - cut) * size,
    y: at.y - height * (foot.y - cut) * size,
    width: width * paint * size,
    height: height * paint * size,
  };
}

/** Every pixel of a drawing. The sails turn over the mill, and `onIslet` adds the rock. */
function wholeOf(sprite: SpriteName, at: Point, size: number, onIslet: boolean): Rect {
  const whole = rectOf(sprite, at, size, 1);
  if (sprite === "windmill") {
    const top = at.y - SAILS_HUB - SPRITES.sails.height / 2;
    return { ...whole, y: top, height: whole.y + whole.height - top };
  }
  if (!onIslet) return whole;
  const x = Math.min(whole.x, at.x - ISLET_BOX.half);
  const right = Math.max(whole.x + whole.width, at.x + ISLET_BOX.half);
  const y = Math.min(whole.y, at.y - ISLET_BOX.top);
  const bottom = Math.max(whole.y + whole.height, at.y + ISLET_BOX.bottom);
  return { x, y, width: right - x, height: bottom - y };
}

/** A tree has a thin foot under a wide crown, and a gate stands on the ends of its width. */
export function reachOf(sprite: SpriteName, size = 1): number {
  const { width, shade } = SPRITES[sprite];
  return shade > 0 ? TREE_REACH * size : Math.min(MOST_REACH, width * CELLS_PER_PIXEL * size);
}

/** The rectangle that the layout keeps for this place. */
export function boundsOf({ width, depth }: PlacePlan): Rect {
  const { top, right, bottom, left } = metrics.overflow;
  return {
    x: -depth * HALF_WIDTH - left,
    y: -top,
    width: (width + depth) * HALF_WIDTH + left + right,
    height: (width + depth) * HALF_HEIGHT + top + bottom,
  };
}

function squaresOf({ x, y, width, height }: Rect): string[] {
  const keys: string[] = [];
  for (let col = Math.floor(x / SQUARE); col * SQUARE < x + width; col += 1) {
    for (let row = Math.floor(y / SQUARE); row * SQUARE < y + height; row += 1) {
      keys.push(`${col}:${row}`);
    }
  }
  return keys;
}

const toGrid = ({ x, y }: Point) => ({
  u: (x / HALF_WIDTH + y / HALF_HEIGHT) / 2,
  v: (y / HALF_HEIGHT - x / HALF_WIDTH) / 2,
});

export class Room {
  readonly props: Prop[] = [];
  private readonly spots: Record<Zone, Spot[]> = { meadow: [], shore: [], beach: [], sea: [] };
  private readonly blocks = new Map<string, Block[]>();
  /** Wishes that found no spot. The free room only shrinks, so they never find one later. */
  private readonly hopeless = new Set<string>();
  private readonly taken: { u: number; v: number; reach: number }[] = [];
  private readonly bounds: Rect;
  private readonly loose: Shape;
  private readonly greens: readonly Area[];

  constructor(
    private readonly plan: PlacePlan,
    private readonly land: Land
  ) {
    this.bounds = boundsOf(plan);
    this.loose = looseGround(plan, this.bounds);
    this.greens = greensOf(plan);
    this.blockSeats();
    this.findLand();
  }

  /** Adds the spots outside the coast. `beach` is the width of the sand at an angle, in cells. */
  openWater(beach: (angle: number) => number) {
    this.findBeach(beach);
    this.findSea(beach);
  }

  block(rect: Rect, y: number, hides = CLEAR) {
    for (const key of squaresOf(rect)) {
      const near = this.blocks.get(key);
      if (near) near.push({ rect, y, hides });
      else this.blocks.set(key, [{ rect, y, hides }]);
    }
  }

  take(u: number, v: number, reach: number) {
    this.taken.push({ u, v, reach });
    for (const zone of ZONES) {
      this.spots[zone] = this.spots[zone].filter(
        spot => Math.hypot(spot.u - u, spot.v - v) > reach + LEAST_REACH
      );
    }
  }

  /** Free grid cells around a spot of the shore. */
  private roomAt({ u, v, edge }: Spot): number {
    let room = edge * 0.85;
    for (const area of this.greens) {
      room = Math.min(room, gapTo(area, u, v));
    }
    for (const other of this.taken) {
      room = Math.min(room, Math.hypot(u - other.u, v - other.v) - other.reach);
    }
    return room;
  }

  /** The widest free place on the shore. */
  widest(least: number, most: number): { u: number; v: number; room: number } | null {
    let best: { u: number; v: number; room: number } | null = null;
    let bestScore = 0;
    for (const place of this.spots.shore) {
      const { u, v, roll } = place;
      const room = Math.min(most, this.roomAt(place));
      const score = room + roll * 0.12;
      if (room >= least && score > bestScore) [best, bestScore] = [{ u, v, room }, score];
    }
    return best;
  }

  /** Free points for small marks on the ground. */
  scatter(zones: readonly Zone[], share: number, salt: number): Point[] {
    const isFree = ({ u, v, at, roll }: Spot) =>
      (roll * salt) % 1 < share &&
      this.taken.every(other => Math.hypot(u - other.u, v - other.v) > other.reach) &&
      this.near({ ...at, width: 1, height: 1 }).every(
        ({ rect, hides }) => hides > 0 || overlap(rect, { ...at, width: 1, height: 1 }) === 0
      );
    const points: Point[] = [];
    for (const zone of zones) {
      for (const spot of this.spots[zone]) if (isFree(spot)) points.push(spot.at);
    }
    return points;
  }

  /** Puts an object on the best free spot, or nowhere. */
  place(sprite: SpriteName, wish: Wish): Spot | null {
    const { zones, key, score, beside, apart = 0, size = 1, onIslet = false } = wish;
    const ask = `${sprite}:${size}:${apart}:${zones.join()}`;
    if (this.hopeless.has(ask)) return null;
    const turn = 1 + chance(this.plan.computerId, sprite, key) * 997;
    let best: Spot | null = null;
    let bestScore = -Infinity;
    for (const spot of zones.flatMap(zone => this.spots[zone])) {
      let value = ((spot.roll * turn) % 1) + (score?.(spot) ?? 0);
      if (beside) {
        const away = Math.hypot(spot.u - beside.u, spot.v - beside.v);
        if (away > BESIDE_MOST) continue;
        value -= Math.abs(away - BESIDE) * BESIDE_WEIGHT;
      }
      if (value > bestScore && this.fits(sprite, spot, apart, size, onIslet))
        [best, bestScore] = [spot, value];
    }
    if (!best) {
      if (!beside) this.hopeless.add(ask);
      return null;
    }
    this.put({ sprite, at: best.at, small: wish.small ?? false, size, loop: wish.loop }, best);
    return best;
  }

  /** Puts an object on a given point, and keeps other things away from it. */
  put(prop: Prop, { u, v }: { u: number; v: number }, hides = HIDDEN) {
    this.props.push(prop);
    this.take(u, v, reachOf(prop.sprite, prop.size));
    this.block(rectOf(prop.sprite, prop.at, prop.size), prop.at.y, hides);
  }

  fits(
    sprite: SpriteName,
    { u, v, at, zone, edge }: Spot,
    apart = 0,
    size = 1,
    onIslet = false
  ): boolean {
    const reach = reachOf(sprite, size);
    if (zone === "shore" && edge < COAST_ROOM + reach * (reach > LOW_REACH ? 0.6 : 0.25))
      return false;
    for (const other of this.taken) {
      if (Math.hypot(u - other.u, v - other.v) < reach + other.reach + apart) return false;
    }
    return (
      this.isClear(rectOf(sprite, at, size), at.y, zone === "sea") &&
      this.isOffLabels(sprite, wholeOf(sprite, at, size, onIslet), onIslet)
    );
  }

  /** The label of this island stands above it, and the label of another one can stand below it. */
  private isOffLabels(sprite: SpriteName, whole: Rect, onIslet: boolean): boolean {
    if (whole.y < this.bounds.y) return false;
    if (!onIslet && !isTreeOrRock(sprite)) return true;
    const { x, y, width, height } = whole;
    return [x, x + width].every(
      side => holds(this.loose, { x: side, y }) && holds(this.loose, { x: side, y: y + height })
    );
  }

  private isClear(rect: Rect, y: number, afloat: boolean): boolean {
    const { bounds } = this;
    if (
      rect.x < bounds.x ||
      rect.y + rect.height > bounds.y + bounds.height ||
      rect.x + rect.width > bounds.x + bounds.width
    ) {
      return false;
    }
    return this.near(rect).every(block => {
      const common = overlap(rect, block.rect);
      if (common === 0) return true;
      if (block.hides === CLEAR || afloat) return false;
      const hidden = y > block.y ? block.rect : rect;
      return common < hidden.width * hidden.height * block.hides;
    });
  }

  private near(rect: Rect): Block[] {
    return squaresOf(rect).flatMap(key => this.blocks.get(key) ?? []);
  }

  private blockSeats() {
    const feet = new Map(this.plan.seats.map(seat => [seat.id, project(seat.at)]));
    for (const { id, kind, at, home, parentSeatId } of this.plan.seats) {
      const { x, y } = feet.get(id)!;
      const { half, top } = BODY[kind === "leader" ? "leader" : "child"];
      this.block({ x: x - half, y: y - top, width: half * 2, height: top }, y);
      this.block(
        { x: x - NAME.half, y: y + NAME.top, width: NAME.half * 2, height: NAME.height },
        y
      );
      if (home) {
        const { left, right, top: roof, bottom } = HOME_REACH;
        this.block({ x: x - left, y: y - roof, width: left + right, height: roof + bottom }, y);
      } else if (at.level > 0) {
        const wide = HILL_REACH * HALF_WIDTH * 1.5;
        const foot = onGround(at.u, at.v).y;
        this.block({ x: x - wide / 2, y, width: wide, height: foot - y + 40 }, foot + 40, HIDDEN);
      }
      const parent = parentSeatId === null ? undefined : feet.get(parentSeatId);
      if (!parent) continue;
      for (let part = 1; part <= LINE_PARTS; part += 1) {
        const share = part / LINE_PARTS;
        const px = parent.x + (x - parent.x) * share;
        const py = parent.y + (y - LINE_END - parent.y) * share;
        this.block(
          { x: px - LINE_HALF, y: py - LINE_HALF, width: LINE_HALF * 2, height: LINE_HALF * 2 },
          y
        );
      }
    }
  }

  /** The spot at a grid point of the shore, or nothing when no land is free there. */
  shoreAt(u: number, v: number): Spot | null {
    const { edge } = this.land.whereIs(u, v);
    const gap = Math.min(Infinity, ...this.greens.map(area => gapTo(area, u, v)));
    if (gap < MEADOW_FRONT || edge < COAST_ROOM || this.isHill(u, v)) return null;
    const { x, y } = onGround(u, v);
    return { u, v, at: { x, y: y + SHORE_DROP }, zone: "shore", edge, roll: 0 };
  }

  private isHill(u: number, v: number): boolean {
    return this.plan.seats.some(
      ({ at, home }) =>
        at.level > 0 && !home && Math.max(Math.abs(at.u - u), Math.abs(at.v - v)) < HILL_REACH
    );
  }

  private *grid(name: string) {
    const { computerId, width, depth } = this.plan;
    for (let col = -OUTSIDE; col * PITCH < width + OUTSIDE * PITCH; col += 1) {
      for (let row = -OUTSIDE; row * PITCH < depth + OUTSIDE * PITCH; row += 1) {
        const roll = chance(computerId, name, col, row);
        const u = (col + 0.5 + (((roll * 61) % 1) - 0.5) * JITTER) * PITCH;
        const v = (row + 0.5 + (((roll * 733) % 1) - 0.5) * JITTER) * PITCH;
        yield { u, v, roll };
      }
    }
  }

  private findLand() {
    for (const { u, v, roll } of this.grid("spot")) {
      const gap = Math.min(Infinity, ...this.greens.map(area => gapTo(area, u, v)));
      if (gap < -MEADOW_INSIDE) {
        if (this.isHill(u, v)) continue;
        const { edge } = this.land.whereIs(u, v);
        this.spots.meadow.push({ u, v, at: onGround(u, v), zone: "meadow", edge, roll });
        continue;
      }
      const shore = this.shoreAt(u, v);
      if (shore) this.spots.shore.push({ ...shore, roll });
    }
  }

  private findBeach(beach: (angle: number) => number) {
    for (const { u, v, roll } of this.grid("beach")) {
      if (this.land.depthAt(u, v) > 0) continue;
      const { angle, edge } = this.land.whereIs(u, v);
      const isFront = Math.cos(angle) + Math.sin(angle) > FRONT_LEAST;
      if (!isFront || edge > -BEACH_BACK || edge < BEACH_FRONT - beach(angle)) continue;
      const { x, y } = onGround(u, v);
      this.spots.beach.push({ u, v, at: { x, y: y + WATER_DROP - 2 }, zone: "beach", edge, roll });
    }
  }

  private findSea(beach: (angle: number) => number) {
    const { x: left, y: top, width, height } = this.bounds;
    for (let col = 0; col < width / SEA_PITCH; col += 1) {
      for (let row = 0; row < height / SEA_PITCH; row += 1) {
        const roll = chance(this.plan.computerId, "sea", col, row);
        const x = left + (col + 0.5 + (((roll * 61) % 1) - 0.5) * JITTER) * SEA_PITCH;
        const y = top + (row + 0.5 + (((roll * 733) % 1) - 0.5) * JITTER) * SEA_PITCH;
        // The land hides the water behind it, so a spot is free of both levels.
        const low = toGrid({ x, y: y - WATER_DROP });
        const high = toGrid({ x, y: y - SHORE_DROP + 14 });
        if (this.land.depthAt(high.u, high.v) > 0) continue;
        const place = this.land.whereIs(low.u, low.v);
        const edge = Math.max(
          place.edge + beach(place.angle),
          this.land.whereIs(high.u, high.v).edge
        );
        if (edge > -SEA_ROOM) continue;
        this.spots.sea.push({ ...low, at: { x, y }, zone: "sea", edge, roll });
      }
    }
  }
}

function gapTo(
  area: { u: number; v: number; width: number; depth: number },
  u: number,
  v: number
): number {
  const du = Math.max(area.u - u, u - area.u - area.width);
  const dv = Math.max(area.v - v, v - area.v - area.depth);
  return Math.hypot(Math.max(du, 0), Math.max(dv, 0)) + Math.min(Math.max(du, dv), 0);
}
