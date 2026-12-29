/**
 * The cut art of the islands. Sizes are world pixels, and the files have at least twice as many.
 * The list has addresses only, so an image loads when a place that shows it is on the map.
 */
const FILES = import.meta.glob<string>("./art/*.webp", {
  eager: true,
  import: "default",
  query: "?url&no-inline",
});

export type SpriteName =
  | "cottage"
  | "stone-house"
  | "lighthouse"
  | "observatory"
  | "oak"
  | "maple"
  | "pine"
  | "lilac"
  | "birch"
  | "bush"
  | "boulder"
  | "stones"
  | "boat"
  | "anchor"
  | "bare-tree"
  | "beehive"
  | "bench"
  | "bones"
  | "buoy"
  | "cactus-round"
  | "cactus"
  | "campfire"
  | "canoe"
  | "cart"
  | "crates"
  | "crystals"
  | "duck"
  | "fence-left"
  | "fence"
  | "fern"
  | "fish-rack"
  | "floe"
  | "flowers-pink"
  | "flowers-violet"
  | "flowers-white"
  | "gate"
  | "gull"
  | "hammock"
  | "hay"
  | "ice-spikes"
  | "igloo"
  | "lantern"
  | "lilies"
  | "log-pile"
  | "mushrooms-small"
  | "mushrooms"
  | "net-rack"
  | "palm-left"
  | "palm"
  | "parasol"
  | "pots"
  | "pumpkins"
  | "reeds"
  | "ruin"
  | "sailboat"
  | "sails"
  | "sandcastle"
  | "scarecrow"
  | "sea-rocks"
  | "shells"
  | "sled"
  | "snow-pile"
  | "snowman"
  | "stump"
  | "surfboards"
  | "tent-red"
  | "tent"
  | "well"
  | "whale"
  | "windmill";

export interface Sprite {
  width: number;
  height: number;
  /** The point that stands on the ground, in shares of the size. */
  foot: { x: number; y: number };
  /** Radius of the shadow under it. */
  shade: number;
}

export const SPRITES: Readonly<Record<SpriteName, Sprite>> = {
  cottage: { width: 112, height: 134, foot: { x: 0.5, y: 0.84 }, shade: 0 },
  "stone-house": { width: 106, height: 120, foot: { x: 0.5, y: 0.84 }, shade: 0 },
  lighthouse: { width: 70, height: 145, foot: { x: 0.5, y: 0.91 }, shade: 0 },
  observatory: { width: 95, height: 124, foot: { x: 0.5, y: 0.88 }, shade: 0 },
  oak: { width: 92, height: 112, foot: { x: 0.5, y: 0.96 }, shade: 24 },
  maple: { width: 86, height: 108, foot: { x: 0.5, y: 0.96 }, shade: 22 },
  pine: { width: 83, height: 122, foot: { x: 0.5, y: 0.96 }, shade: 24 },
  lilac: { width: 87, height: 108, foot: { x: 0.5, y: 0.96 }, shade: 22 },
  birch: { width: 64, height: 112, foot: { x: 0.5, y: 0.96 }, shade: 18 },
  bush: { width: 43, height: 36, foot: { x: 0.5, y: 0.86 }, shade: 0 },
  boulder: { width: 52, height: 44, foot: { x: 0.5, y: 0.84 }, shade: 0 },
  stones: { width: 37, height: 27, foot: { x: 0.5, y: 0.8 }, shade: 0 },
  boat: { width: 66, height: 44, foot: { x: 0.5, y: 0.72 }, shade: 0 },
  anchor: { width: 44, height: 50, foot: { x: 0.5, y: 0.76 }, shade: 0 },
  "bare-tree": { width: 78, height: 100, foot: { x: 0.487, y: 0.9 }, shade: 16 },
  beehive: { width: 36, height: 56, foot: { x: 0.5, y: 0.75 }, shade: 0 },
  bench: { width: 54, height: 54, foot: { x: 0.481, y: 0.741 }, shade: 0 },
  bones: { width: 48, height: 46, foot: { x: 0.542, y: 0.826 }, shade: 0 },
  buoy: { width: 32, height: 42, foot: { x: 0.5, y: 0.81 }, shade: 0 },
  "cactus-round": { width: 46, height: 36, foot: { x: 0.478, y: 0.778 }, shade: 0 },
  cactus: { width: 58, height: 80, foot: { x: 0.483, y: 0.825 }, shade: 0 },
  campfire: { width: 50, height: 48, foot: { x: 0.52, y: 0.667 }, shade: 0 },
  canoe: { width: 78, height: 32, foot: { x: 0.487, y: 0.625 }, shade: 0 },
  cart: { width: 70, height: 54, foot: { x: 0.4, y: 0.667 }, shade: 0 },
  crates: { width: 56, height: 52, foot: { x: 0.429, y: 0.769 }, shade: 0 },
  crystals: { width: 62, height: 68, foot: { x: 0.516, y: 0.794 }, shade: 0 },
  duck: { width: 32, height: 24, foot: { x: 0.5, y: 0.583 }, shade: 0 },
  "fence-left": { width: 70, height: 66, foot: { x: 0.486, y: 0.667 }, shade: 0 },
  fence: { width: 70, height: 66, foot: { x: 0.486, y: 0.667 }, shade: 0 },
  fern: { width: 48, height: 36, foot: { x: 0.5, y: 0.833 }, shade: 0 },
  "fish-rack": { width: 62, height: 56, foot: { x: 0.452, y: 0.679 }, shade: 0 },
  floe: { width: 76, height: 42, foot: { x: 0.5, y: 0.571 }, shade: 0 },
  "flowers-pink": { width: 40, height: 40, foot: { x: 0.5, y: 0.7 }, shade: 0 },
  "flowers-violet": { width: 42, height: 38, foot: { x: 0.476, y: 0.737 }, shade: 0 },
  "flowers-white": { width: 38, height: 40, foot: { x: 0.474, y: 0.7 }, shade: 0 },
  gate: { width: 100, height: 96, foot: { x: 0.5, y: 0.854 }, shade: 0 },
  gull: { width: 36, height: 26, foot: { x: 0.5, y: 0.615 }, shade: 0 },
  hammock: { width: 82, height: 58, foot: { x: 0.488, y: 0.621 }, shade: 0 },
  hay: { width: 64, height: 64, foot: { x: 0.469, y: 0.688 }, shade: 0 },
  "ice-spikes": { width: 44, height: 52, foot: { x: 0.5, y: 0.808 }, shade: 0 },
  igloo: { width: 80, height: 62, foot: { x: 0.5, y: 0.613 }, shade: 0 },
  lantern: { width: 36, height: 62, foot: { x: 0.5, y: 0.806 }, shade: 0 },
  lilies: { width: 46, height: 26, foot: { x: 0.522, y: 0.462 }, shade: 0 },
  "log-pile": { width: 74, height: 70, foot: { x: 0.405, y: 0.629 }, shade: 0 },
  "mushrooms-small": { width: 36, height: 30, foot: { x: 0.444, y: 0.733 }, shade: 0 },
  mushrooms: { width: 66, height: 66, foot: { x: 0.485, y: 0.818 }, shade: 0 },
  "net-rack": { width: 68, height: 56, foot: { x: 0.529, y: 0.714 }, shade: 0 },
  "palm-left": { width: 92, height: 112, foot: { x: 0.696, y: 0.929 }, shade: 20 },
  palm: { width: 92, height: 112, foot: { x: 0.348, y: 0.929 }, shade: 20 },
  parasol: { width: 84, height: 82, foot: { x: 0.452, y: 0.732 }, shade: 0 },
  pots: { width: 48, height: 50, foot: { x: 0.5, y: 0.72 }, shade: 0 },
  pumpkins: { width: 46, height: 38, foot: { x: 0.478, y: 0.632 }, shade: 0 },
  reeds: { width: 44, height: 50, foot: { x: 0.5, y: 0.8 }, shade: 0 },
  ruin: { width: 82, height: 104, foot: { x: 0.537, y: 0.731 }, shade: 0 },
  sailboat: { width: 68, height: 92, foot: { x: 0.471, y: 0.826 }, shade: 0 },
  sails: { width: 116, height: 116, foot: { x: 0.5, y: 0.5 }, shade: 0 },
  sandcastle: { width: 52, height: 48, foot: { x: 0.5, y: 0.708 }, shade: 0 },
  scarecrow: { width: 58, height: 76, foot: { x: 0.483, y: 0.842 }, shade: 0 },
  "sea-rocks": { width: 58, height: 34, foot: { x: 0.517, y: 0.647 }, shade: 0 },
  shells: { width: 40, height: 24, foot: { x: 0.45, y: 0.583 }, shade: 0 },
  sled: { width: 70, height: 42, foot: { x: 0.429, y: 0.571 }, shade: 0 },
  "snow-pile": { width: 56, height: 30, foot: { x: 0.5, y: 0.6 }, shade: 0 },
  snowman: { width: 52, height: 70, foot: { x: 0.5, y: 0.857 }, shade: 0 },
  stump: { width: 48, height: 52, foot: { x: 0.5, y: 0.769 }, shade: 0 },
  surfboards: { width: 48, height: 66, foot: { x: 0.458, y: 0.818 }, shade: 0 },
  "tent-red": { width: 96, height: 88, foot: { x: 0.479, y: 0.614 }, shade: 0 },
  tent: { width: 96, height: 88, foot: { x: 0.479, y: 0.614 }, shade: 0 },
  well: { width: 56, height: 76, foot: { x: 0.5, y: 0.816 }, shade: 0 },
  whale: { width: 62, height: 46, foot: { x: 0.484, y: 0.652 }, shade: 0 },
  windmill: { width: 64, height: 142, foot: { x: 0.5, y: 0.873 }, shade: 0 },
};

/** Pixels from the foot of the windmill to the middle of its sails. */
export const SAILS_HUB = 100;

export type HomeName = "home-chimney" | "home-pot" | "home-flag" | "home-flowers";

function urlOf(file: string): string {
  const url = FILES[`./art/${file}.webp`];
  if (!url) throw new Error(`No sprite for ${file}`);
  return url;
}

/** Only a thing that stands on cold islands and on warm ones has a second file. */
export const spriteUrl = (name: SpriteName, winter: boolean) =>
  (winter ? FILES[`./art/${name}-winter.webp`] : undefined) ?? urlOf(name);

export const homeUrl = (name: HomeName, second: boolean) => urlOf(second ? `${name}-2` : name);
