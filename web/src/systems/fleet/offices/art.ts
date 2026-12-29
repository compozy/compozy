/**
 * The cut furniture. Sizes are world pixels; the files are three times larger. This module has only
 * the addresses of the files. An image loads when an office in the view draws it.
 */
import { FLOOR_SIZES, WALL_SIZES } from "./art-sizes";

const FILES = import.meta.glob<string>("./art/*.webp", {
  eager: true,
  import: "default",
  query: "?url&no-inline",
});

/** The furniture of the seats. A seat knows where each picture stands. */
const SEAT_SIZES = {
  "desk-mug": [76, 65],
  "desk-papers": [76, 71],
  "desk-plant": [76, 65],
  "desk-book": [76, 71],
  "lead-monitor": [103, 100],
  "lead-laptop": [103, 87],
  beanbag: [84, 72],
  table: [58, 45],
  "home-mug": [74, 64],
  "home-plant": [74, 65],
  "home-papers": [74, 65],
  "home-book": [74, 65],
  "own-cactus": [21, 37],
  "own-globe": [23, 42],
  "own-guitar": [20, 47],
  "own-telescope": [34, 44],
  "own-rocket": [25, 44],
  "own-books": [27, 36],
  "own-radio": [30, 38],
  "own-easel": [27, 47],
  "own-cat": [40, 40],
} as const;

/** The first furniture of the offices, in the format of `FLOOR_SIZES`. */
const FIRST_SIZES = {
  "plant-tall": [46, 77, 23, 58, 0.5, 0.5],
  "plant-snake": [34, 70, 17, 51, 0.5, 0.5],
  "plant-bush": [42, 53, 21, 34, 0.5, 0.5],
  cooler: [32, 80, 16, 62, 0.38, 0.38],
  lamp: [50, 71, 25, 44, 0.6, 0.59],
  sofa: [104, 89, 63, 31, 1, 1.5],
  table: [58, 45, 29, 13, 0.7, 0.7],
} as const;

export type ArtName = keyof typeof SEAT_SIZES;
export type WallItem = keyof typeof WALL_SIZES;
export type FloorItem = keyof typeof FLOOR_SIZES | keyof typeof FIRST_SIZES;

interface Art {
  url: string;
  width: number;
  height: number;
}

function urlOf(name: string): string {
  const url = FILES[`./art/${name}.webp`];
  if (!url) throw new Error(`No art for ${name}`);
  return url;
}

export function art(name: ArtName): Art {
  const [width, height] = SEAT_SIZES[name];
  return { url: urlOf(name), width, height };
}

/** A picture of a thing. `left` and `top` are the way from its corner to the corner of the thing. */
interface ThingArt extends Art {
  left: number;
  top: number;
}

interface WallArt extends ThingArt {
  /** The size of the thing without its thick side. World pixels. */
  box: { width: number; height: number };
}

export function wallArt(name: WallItem): WallArt {
  const [width, height, left, top, boxWidth, boxHeight] = WALL_SIZES[name];
  return {
    url: urlOf(name),
    width,
    height,
    left,
    top,
    box: { width: boxWidth, height: boxHeight },
  };
}

interface FloorArt extends ThingArt {
  /** The part of the floor that it covers. Grid cells. */
  foot: { width: number; depth: number };
}

const FLOOR = { ...FLOOR_SIZES, ...FIRST_SIZES };

/** `top` is also the height of the thing at its back corner. */
export function floorArt(name: FloorItem): FloorArt {
  const [width, height, left, top, footWidth, footDepth] = FLOOR[name];
  return {
    url: urlOf(name),
    width,
    height,
    left,
    top,
    foot: { width: footWidth, depth: footDepth },
  };
}
