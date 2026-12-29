/**
 * The art files of the City, at twice their drawn size. Each building file holds one hue. The address
 * of a file costs nothing: the browser reads the file when a place that shows it is on the screen.
 */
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

// `no-inline` keeps the small files out of the script of the style.
const FILES = import.meta.glob<string>(["./art/*.webp", "./art/props/*.webp"], {
  eager: true,
  import: "default",
  query: "?url&no-inline",
});

/** The art that the far view shows, with one quarter of the pixels. */
const FAR_FILES = import.meta.glob<string>("./art/far/*.webp", {
  eager: true,
  import: "default",
  query: "?url&no-inline",
});

function urlOf(folder: string, name: string, far: boolean): string {
  const small = far ? FAR_FILES[`./art/far/${name}.webp`] : undefined;
  const url = small ?? FILES[`${folder}/${name}.webp`];
  if (!url) throw new Error(`No city art ${name}`);
  return url;
}

export const artUrl = (name: string, far = false) => urlOf("./art", name, far);
export const propUrl = (name: string, far = false) => urlOf("./art/props", name, far);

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

/** The building of a seat. It stays the same while the height of the seat stays. */
export const modelOf = (id: string, level: number): Model => pick(modelsOf(level), id, MODEL_SEED);

export interface Building {
  url: string;
  /** The file around the ground point of the seat. */
  box: { left: number; top: number; width: number; height: number };
  /** Hides the part of a taller model below the street. */
  clip: string | undefined;
}

export function buildingOf(id: string, level: number, tone: Tone, far: boolean): Building {
  const { name, side, height: full } = modelOf(id, level);
  const url = artUrl(`${name}-${tone}`, far);
  const [halfWidth, halfDepth] = [side * HALF_WIDTH, side * HALF_HEIGHT];
  const width = (halfWidth + PAD) * 2;
  const top = halfDepth + PARAPET + PAD;
  const height = SHOP_HEIGHT + rise(level);
  const box = { left: -halfWidth - PAD, top: -top, width, height: top + halfDepth + full + PAD };
  const corner = top + height + PAD;
  const clip =
    full - height > 1
      ? `polygon(0 0, 100% 0, 100% ${corner}px, 50% ${corner + halfDepth}px, 0 ${corner}px)`
      : undefined;
  return { url, box, clip };
}
