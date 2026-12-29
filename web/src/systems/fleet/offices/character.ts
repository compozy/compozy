/**
 * What kind of office a computer has. Each one mixes its own floor, walls, windows and things, so
 * two offices side by side never look like copies with another color.
 */
import type { FloorItem, WallItem } from "./art";
import { hashOf } from "./iso";

export type FloorPattern = "planks" | "long" | "herringbone" | "checker" | "slabs" | "tiles";
export type WallFinish = "brick" | "panel" | "stripe" | "tile" | "band" | "blocks" | "boards";
export type WindowKind = "grid" | "wide" | "arch" | "blind" | "curtain" | "round";
export type WindowView = "city" | "hills" | "trees" | "sea";

/** A zone on the free floor. `kits.ts` says what stands in each one. */
export type KitName =
  | "lounge"
  | "meeting"
  | "briefing"
  | "pingpong"
  | "foosball"
  | "reading"
  | "bar"
  | "island"
  | "project"
  | "train"
  | "chess"
  | "easel"
  | "mats"
  | "cushions";

export interface RoomCharacter {
  floor: FloorPattern;
  finish: WallFinish;
  window: WindowKind;
  /** The hue of its rugs, curtains and door mat. */
  rugHue: number;
  /** What hangs on the walls. */
  wall: readonly WallItem[];
  /** What stands along the walls. */
  along: readonly FloorItem[];
  kits: readonly KitName[];
  small: readonly FloorItem[];
}

const CHARACTERS: readonly RoomCharacter[] = [
  // A loft of makers.
  {
    floor: "long",
    finish: "brick",
    window: "grid",
    rugHue: 215,
    wall: ["w-bike", "w-posters", "w-screen", "w-decks", "w-robot"],
    along: ["f-records", "plant-tall", "f-cabinet", "f-boxes", "f-coats"],
    kits: ["lounge", "bar", "mats", "foosball"],
    small: ["s-board", "s-bag", "s-cat", "s-books", "s-plant"],
  },
  // A library with an old clock.
  {
    floor: "herringbone",
    finish: "panel",
    window: "curtain",
    rugHue: 28,
    wall: ["w-picture", "w-clock", "w-frames", "w-hats", "w-map"],
    along: ["f-bookcase", "f-ladder", "lamp", "f-cabinet", "f-files"],
    kits: ["reading", "chess", "cushions", "meeting"],
    small: ["s-cat", "s-books", "s-open", "s-slippers", "s-fern"],
  },
  // A laboratory.
  {
    floor: "tiles",
    finish: "blocks",
    window: "blind",
    rugHue: 250,
    wall: ["w-board", "w-screen", "w-tools", "w-robot", "w-air"],
    along: ["f-servers", "f-bench", "f-files", "cooler", "f-printer"],
    kits: ["project", "briefing", "easel", "meeting"],
    small: ["s-cable", "s-vac", "s-box-open", "s-tools", "s-bin"],
  },
  // A greenhouse.
  {
    floor: "slabs",
    finish: "boards",
    window: "arch",
    rugHue: 95,
    wall: ["w-plants", "w-posters", "w-shelves", "w-calendar", "w-picture"],
    along: ["f-plants", "f-tank", "f-planter", "plant-tall", "plant-bush"],
    kits: ["island", "reading", "cushions", "lounge"],
    small: ["s-can", "s-monstera", "s-fern", "s-plant", "s-cat-black"],
  },
  // A play room.
  {
    floor: "checker",
    finish: "stripe",
    window: "round",
    rugHue: 330,
    wall: ["w-flags", "w-dart", "w-decks", "w-boards", "w-robot"],
    along: ["f-arcade", "f-vending", "f-lockers", "plant-snake", "cooler"],
    kits: ["pingpong", "foosball", "cushions", "mats"],
    small: ["s-ball", "s-board", "s-cube", "s-plane", "s-bag"],
  },
  // A cafe.
  {
    floor: "tiles",
    finish: "tile",
    window: "wide",
    rugHue: 12,
    wall: ["w-cups", "w-menu", "w-shelf", "w-clock", "w-posters"],
    along: ["f-kitchen", "f-fridge", "plant-bush", "f-vending", "f-records"],
    kits: ["bar", "lounge", "chess", "reading"],
    small: ["s-plant", "s-open", "s-cat-black", "s-bag", "s-fern"],
  },
  // A workshop.
  {
    floor: "planks",
    finish: "boards",
    window: "grid",
    rugHue: 140,
    wall: ["w-tools", "w-kanban", "w-bike", "w-coats", "w-calendar"],
    along: ["f-bench", "f-lockers", "f-boxes", "f-ladder", "f-cabinet"],
    kits: ["train", "project", "briefing", "easel"],
    small: ["s-tools", "s-cable", "s-box-open", "s-bin", "s-box"],
  },
  // A map room, for a team with plans.
  {
    floor: "herringbone",
    finish: "band",
    window: "wide",
    rugHue: 260,
    wall: ["w-map", "w-clocks", "w-kanban", "w-frames", "w-flags"],
    along: ["f-files", "f-printer", "f-bookcase", "plant-tall", "f-coats"],
    kits: ["briefing", "meeting", "train", "lounge"],
    small: ["s-plane", "s-bin", "s-books", "s-box", "s-plant"],
  },
  // A music room.
  {
    floor: "long",
    finish: "stripe",
    window: "arch",
    rugHue: 350,
    wall: ["w-posters", "w-shelves", "w-frames", "w-lamp", "w-hats"],
    along: ["f-piano", "f-records", "lamp", "plant-snake", "f-bookcase"],
    kits: ["cushions", "lounge", "reading", "mats"],
    small: ["s-cat", "s-open", "s-cable", "s-bag", "s-slippers"],
  },
];

/** Every office can use these after its own things. */
export const COMMON = {
  wall: [
    "w-board",
    "w-picture",
    "w-plants",
    "w-shelf",
    "w-kanban",
    "w-frames",
    "w-clock",
    "w-map",
    "w-shelves",
    "w-posters",
    "w-coats",
    "w-screen",
  ],
  /** They fill a short piece of free wall. */
  filler: ["w-lamp", "w-calendar", "w-robot", "w-switch", "w-hats", "w-air"],
  along: [
    "plant-tall",
    "f-radiator",
    "f-cabinet",
    "cooler",
    "plant-snake",
    "f-bookcase",
    "lamp",
    "f-boxes",
    "f-planter",
    "f-files",
    "plant-bush",
    "f-printer",
    "f-coats",
    "f-tank",
    "f-lockers",
    "f-fridge",
  ],
  /** A long wall can have more than one of these. */
  again: [
    "plant-tall",
    "f-planter",
    "f-radiator",
    "plant-snake",
    "f-cabinet",
    "plant-bush",
    "f-bookcase",
    "f-files",
  ],
  kits: [
    "lounge",
    "meeting",
    "island",
    "reading",
    "pingpong",
    "bar",
    "easel",
    "cushions",
    "chess",
    "briefing",
    "foosball",
    "train",
    "project",
  ],
  small: [
    "s-plant",
    "s-bag",
    "s-books",
    "s-box",
    "s-bin",
    "s-fern",
    "s-cable",
    "s-monstera",
    "s-open",
    "s-plane",
    "s-ball",
    "s-cube",
    "s-can",
  ],
} as const satisfies {
  wall: readonly WallItem[];
  filler: readonly WallItem[];
  along: readonly FloorItem[];
  again: readonly FloorItem[];
  kits: readonly KitName[];
  small: readonly FloorItem[];
};

const VIEWS: readonly WindowView[] = ["city", "hills", "trees", "sea"];
const CHARACTER_SALT = "room-1a:";

const taken = new Map<string, number>();

/** Like the tone: the id picks one, and a second computer with the same pick gets the next free one. */
export function characterOf(computerId: string): RoomCharacter {
  const known = taken.get(computerId);
  if (known !== undefined) return CHARACTERS[known]!;
  const first = hashOf(CHARACTER_SALT + computerId) % CHARACTERS.length;
  const used = new Set(taken.values());
  const order = CHARACTERS.map((_, step) => (first + step) % CHARACTERS.length);
  const index = order.find(option => !used.has(option)) ?? first;
  taken.set(computerId, index);
  return CHARACTERS[index]!;
}

export function viewOf(computerId: string): WindowView {
  return VIEWS[hashOf(`view:${computerId}`) % VIEWS.length]!;
}
