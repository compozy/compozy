/** The painted buildings. Each file holds one building in one hue, at twice its drawn size. */
import type { Seat } from "../contract";
import {
  HALF_HEIGHT,
  HALF_WIDTH,
  PARAPET,
  rise,
  SHOP_HEIGHT,
  SHOP_SIDE,
  TOWER_SIDE,
} from "./geometry";
import type { Tone } from "./palette";
import { pick } from "./stable";

const FILES = import.meta.glob<string>("./art/*.webp", {
  eager: true,
  import: "default",
  query: "?url",
});

/** The same art with one quarter of the pixels. The far view shows hundreds of buildings. */
const FAR_FILES = import.meta.glob<string>("./art/far/*.webp", {
  eager: true,
  import: "default",
  query: "?url",
});

export function farUrl(name: string): string {
  const url = FAR_FILES[`./art/far/${name}.webp`];
  if (!url) throw new Error(`No far city art ${name}`);
  return url;
}

export function artUrl(name: string): string {
  const url = FILES[`./art/${name}.webp`];
  if (!url) throw new Error(`No city art ${name}`);
  return url;
}

interface Model {
  name: string;
  side: number;
  /** World pixels from the roof to the street. */
  height: number;
}

const shop = (name: string): Model => ({ name, side: SHOP_SIDE, height: SHOP_HEIGHT });
const tower = (name: string, level: number): Model => ({
  name,
  side: TOWER_SIDE,
  height: SHOP_HEIGHT + rise(level),
});

const SHOPS = [shop("shop-a"), shop("shop-b"), shop("shop-c"), shop("shop-d")];
const TALL = [tower("tower-a", 1), tower("tower-b", 1)];
const MIDDLE = [tower("mid", 2 / 3)];
const LOW = [tower("low", 1 / 3)];
const MODEL_SEED = 155;
/** Free pixels around the building in each file. */
const PAD = 2;
/** Levels closer than this are equal. */
const SAME = 0.01;

function modelsOf(level: number): readonly Model[] {
  if (level <= SAME) return SHOPS;
  if (level <= 1 / 3 + SAME) return LOW;
  return level <= 2 / 3 + SAME ? MIDDLE : TALL;
}

export interface Building {
  url: string;
  side: number;
  /** The file around the ground point of the seat. */
  box: { left: number; top: number; width: number; height: number };
  /** Hides the part of a taller model below the street. */
  clip: string | undefined;
}

export function buildingOf(seat: Seat, tone: Tone, far: boolean): Building {
  const { name, side, height: full } = pick(modelsOf(seat.at.level), seat.id, MODEL_SEED);
  const url = (far ? farUrl : artUrl)(`${name}-${tone}`);
  const [halfWidth, halfDepth] = [side * HALF_WIDTH, side * HALF_HEIGHT];
  const width = (halfWidth + PAD) * 2;
  const top = halfDepth + PARAPET + PAD;
  const height = SHOP_HEIGHT + rise(seat.at.level);
  const box = { left: -halfWidth - PAD, top: -top, width, height: top + halfDepth + full + PAD };
  const corner = top + height + PAD;
  const clip =
    full - height > 1
      ? `polygon(0 0, 100% 0, 100% ${corner}px, 50% ${corner + halfDepth}px, 0 ${corner}px)`
      : undefined;
  return { url, side, box, clip };
}
