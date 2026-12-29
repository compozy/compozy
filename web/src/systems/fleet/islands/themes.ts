/** The subject of each island: what grows, what people do there, and what the water brings. */
import type { ComputerDevice, FleetComputer } from "../contract";
import type { SpriteName } from "./art";
import { pick } from "./random";

const TONES = ["birch", "autumn", "pine", "heath", "meadow", "clay", "dune", "iris"] as const;
type Tone = (typeof TONES)[number];

/** The look of an island. `winter` is a computer that is offline. */
export type Biome = Tone | "winter";

/** Gives the computers of one fleet different subjects as often as possible. */
const TONE_SALT = 137_661;

/** One large thing with the small things that belong to it. */
export interface Group {
  main: SpriteName;
  near: readonly SpriteName[];
}

export interface Theme {
  trees: readonly SpriteName[];
  /** What the island is known for. A small island has the first one only. */
  landmarks: readonly Group[];
  /** Small scenes. Each computer has its own order. */
  scenes: readonly Group[];
  /** Low things on the free land. */
  low: readonly SpriteName[];
  /** Plants between the sessions and along the coast. */
  plants: readonly SpriteName[];
  /** What the widest free places hold, in this order. */
  clearings: readonly ("pond" | "field")[];
  pondLife: readonly SpriteName[];
  /** Sprites that stand on the bank of a pond. */
  bank: readonly SpriteName[];
  path: "dirt" | "stones" | "boards";
  /** Fences along the coast. */
  fenced: boolean;
  beach: { width: number; things: readonly SpriteName[] };
  sea: readonly SpriteName[];
  /** A tree on the small rocks in the water. */
  islet: SpriteName;
}

export const THEMES: Readonly<Record<Biome, Theme>> = {
  // A farm.
  meadow: {
    trees: ["oak", "oak", "birch"],
    landmarks: [
      { main: "windmill", near: ["hay", "flowers-white"] },
      { main: "well", near: ["flowers-pink", "crates"] },
    ],
    scenes: [
      { main: "cart", near: ["hay", "crates"] },
      { main: "beehive", near: ["beehive", "flowers-violet"] },
      { main: "scarecrow", near: ["pumpkins"] },
    ],
    low: ["bush", "stones", "hay", "bush", "flowers-white"],
    plants: ["flowers-white", "flowers-pink", "flowers-white", "stones"],
    clearings: ["field", "pond", "field"],
    pondLife: ["duck", "lilies"],
    bank: ["reeds", "stones"],
    path: "dirt",
    fenced: true,
    beach: { width: 1.16, things: ["sea-rocks", "canoe", "shells"] },
    sea: ["duck", "sea-rocks", "buoy", "sailboat"],
    islet: "oak",
  },
  // An orchard in autumn.
  autumn: {
    trees: ["maple", "maple", "maple", "birch"],
    landmarks: [
      { main: "cart", near: ["pumpkins", "crates"] },
      { main: "well", near: ["pumpkins", "mushrooms-small"] },
    ],
    scenes: [
      { main: "log-pile", near: ["stump", "mushrooms-small"] },
      { main: "scarecrow", near: ["pumpkins", "pumpkins"] },
      { main: "bench", near: ["pumpkins"] },
      { main: "beehive", near: ["beehive"] },
    ],
    low: ["pumpkins", "stump", "stones", "bush", "mushrooms-small"],
    plants: ["mushrooms-small", "pumpkins", "flowers-white"],
    clearings: ["field", "pond", "field"],
    pondLife: ["duck", "lilies"],
    bank: ["reeds", "stump"],
    path: "dirt",
    fenced: true,
    beach: { width: 1.01, things: ["sea-rocks", "crates", "shells"] },
    sea: ["sea-rocks", "canoe", "duck", "buoy"],
    islet: "maple",
  },
  // A camp in the forest.
  pine: {
    trees: ["pine", "pine", "pine", "birch"],
    landmarks: [
      { main: "tent", near: ["campfire", "log-pile"] },
      { main: "tent-red", near: ["crates", "stump"] },
    ],
    scenes: [
      { main: "stump", near: ["mushrooms-small", "fern"] },
      { main: "log-pile", near: ["fern", "stump"] },
      { main: "boulder", near: ["fern", "mushrooms-small"] },
    ],
    low: ["fern", "boulder", "stump", "stones", "fern"],
    plants: ["fern", "mushrooms-small", "fern", "flowers-violet"],
    clearings: ["pond", "pond"],
    pondLife: ["duck", "lilies"],
    bank: ["reeds", "fern", "boulder"],
    path: "dirt",
    fenced: false,
    beach: { width: 1.09, things: ["canoe", "sea-rocks", "stones"] },
    sea: ["whale", "sea-rocks", "canoe", "buoy"],
    islet: "pine",
  },
  // A garden.
  heath: {
    trees: ["lilac", "lilac", "lilac", "pine"],
    landmarks: [
      { main: "gate", near: ["lantern", "flowers-pink"] },
      { main: "bench", near: ["lantern", "flowers-violet"] },
    ],
    scenes: [
      { main: "lantern", near: ["flowers-pink", "stones"] },
      { main: "boulder", near: ["fern", "flowers-violet"] },
      { main: "bench", near: ["flowers-pink"] },
    ],
    low: ["bush", "flowers-pink", "stones", "lantern", "flowers-violet"],
    plants: ["flowers-pink", "flowers-violet", "flowers-white"],
    clearings: ["pond", "pond"],
    pondLife: ["lilies", "lilies"],
    bank: ["reeds", "lantern", "flowers-violet"],
    path: "stones",
    fenced: false,
    beach: { width: 0.87, things: ["sea-rocks", "lantern", "shells"] },
    sea: ["sea-rocks", "lilies", "duck", "sailboat"],
    islet: "lilac",
  },
  // A place of fishers.
  birch: {
    trees: ["birch", "birch", "oak"],
    landmarks: [
      { main: "net-rack", near: ["crates", "anchor"] },
      { main: "fish-rack", near: ["crates", "stones"] },
    ],
    scenes: [
      { main: "crates", near: ["anchor", "reeds"] },
      { main: "canoe", near: ["log-pile"] },
      { main: "fish-rack", near: ["stump"] },
    ],
    low: ["reeds", "crates", "stones", "bush", "anchor"],
    plants: ["reeds", "flowers-white", "stones", "flowers-violet"],
    clearings: ["pond", "field"],
    pondLife: ["duck", "duck"],
    bank: ["reeds", "reeds", "stones"],
    path: "boards",
    fenced: false,
    beach: { width: 1.38, things: ["canoe", "anchor", "shells", "gull", "net-rack"] },
    sea: ["sailboat", "buoy", "sea-rocks", "canoe", "buoy"],
    islet: "birch",
  },
  // A dry land with old stones.
  clay: {
    trees: ["cactus", "cactus", "palm"],
    landmarks: [
      { main: "ruin", near: ["pots", "cactus-round"] },
      { main: "pots", near: ["bones", "stones"] },
    ],
    scenes: [
      { main: "cactus", near: ["bones", "cactus-round"] },
      { main: "boulder", near: ["cactus-round"] },
      { main: "cart", near: ["pots"] },
    ],
    low: ["cactus-round", "stones", "bones", "boulder", "pots"],
    plants: ["cactus-round", "stones", "flowers-pink"],
    clearings: ["pond"],
    pondLife: ["lilies"],
    bank: ["palm-left", "reeds", "stones"],
    path: "dirt",
    fenced: false,
    beach: { width: 1.38, things: ["sea-rocks", "shells", "pots", "bones"] },
    sea: ["sea-rocks", "sailboat", "buoy", "sea-rocks"],
    islet: "cactus",
  },
  // A warm beach.
  dune: {
    trees: ["palm", "palm-left", "palm"],
    landmarks: [
      { main: "hammock", near: ["surfboards", "flowers-pink"] },
      { main: "parasol", near: ["sandcastle", "shells"] },
    ],
    scenes: [
      { main: "surfboards", near: ["shells"] },
      { main: "campfire", near: ["log-pile"] },
      { main: "parasol", near: ["crates"] },
    ],
    low: ["bush", "stones", "shells", "flowers-pink", "boulder"],
    plants: ["flowers-pink", "shells", "bush", "flowers-white"],
    clearings: ["pond"],
    pondLife: ["lilies"],
    bank: ["reeds", "stones", "palm"],
    path: "boards",
    fenced: false,
    beach: { width: 1.67, things: ["parasol", "sandcastle", "shells", "surfboards", "gull"] },
    sea: ["sailboat", "whale", "buoy", "sea-rocks"],
    islet: "palm",
  },
  // A strange marsh.
  iris: {
    trees: ["lilac", "pine", "lilac"],
    landmarks: [
      { main: "mushrooms", near: ["mushrooms-small", "fern"] },
      { main: "crystals", near: ["stones", "flowers-violet"] },
    ],
    scenes: [
      { main: "crystals", near: ["mushrooms-small"] },
      { main: "mushrooms", near: ["reeds", "fern"] },
      { main: "boulder", near: ["fern", "reeds"] },
    ],
    low: ["reeds", "fern", "mushrooms-small", "stones", "crystals"],
    plants: ["reeds", "fern", "flowers-violet", "mushrooms-small"],
    clearings: ["pond", "pond", "pond"],
    pondLife: ["lilies", "lilies"],
    bank: ["reeds", "reeds", "fern"],
    path: "boards",
    fenced: false,
    beach: { width: 0.87, things: ["sea-rocks", "reeds", "canoe"] },
    sea: ["lilies", "sea-rocks", "lilies", "duck"],
    islet: "crystals",
  },
  // Cold and still.
  winter: {
    trees: ["bare-tree", "pine", "bare-tree"],
    landmarks: [
      { main: "igloo", near: ["snowman", "snow-pile"] },
      { main: "snowman", near: ["sled"] },
    ],
    scenes: [
      { main: "sled", near: ["snow-pile"] },
      { main: "ice-spikes", near: ["snow-pile"] },
      { main: "snowman", near: ["snow-pile"] },
    ],
    low: ["snow-pile", "ice-spikes", "boulder", "stones", "snow-pile"],
    plants: ["snow-pile", "stones", "ice-spikes"],
    clearings: ["pond", "pond"],
    pondLife: [],
    bank: ["snow-pile", "stones"],
    path: "dirt",
    fenced: false,
    beach: { width: 1.09, things: ["snow-pile", "boulder", "ice-spikes"] },
    sea: ["floe", "floe", "ice-spikes", "floe"],
    islet: "bare-tree",
  },
};

export const BUILDINGS: Readonly<Record<ComputerDevice, SpriteName>> = {
  macbook: "cottage",
  "pc-laptop": "cottage",
  "mac-studio": "stone-house",
  "mac-mini": "stone-house",
  imac: "stone-house",
  "pc-tower": "lighthouse",
  server: "lighthouse",
  cloud: "observatory",
};

/** The house of the smallest machine also stands for a computer that does not report its machine. */
export function buildingOf({ device }: Pick<FleetComputer, "device">): SpriteName {
  return device ? BUILDINGS[device] : "cottage";
}

export function biomeOf(computer: FleetComputer): Biome {
  if (computer.link === "offline") return "winter";
  return pick(TONES, computer.id, "biome", TONE_SALT);
}
