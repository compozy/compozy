/**
 * The one source of the agent looks: IDs, English names, own colors, families, reserved heads and
 * the default bodies. `scripts/sync-agent-looks.mjs` gives the IDs and the colors to the daemon, so
 * this file has only data. The words on the screen come from `names.ts` and `bodies/names.ts`.
 */
import type { BodyGroup, BodyId } from "./bodies/contract";
import type { AvatarFamily, CharacterId } from "./contract";

/** Colors of the chooser that some characters cannot wear: a fixed part has almost the same color. */
const AMBER = "#e8b04a";
const BROWN = "#b58e5f";
const PINK = "#e56aa2";

export interface CharacterEntry {
  id: CharacterId;
  name: string;
  color: string;
  /** Colors that make the character unclear. */
  avoidColors?: readonly string[];
}

export interface BodyEntry {
  id: BodyId;
  name: string;
  color: string;
}

/** The order is the order of the chooser. An ID never changes: agents save it. */
export const CHARACTER_CATALOG = {
  robots: [
    { id: "robots/magnet", name: "Magnet", color: "#bf62cf" },
    { id: "robots/bolt", name: "Bolt", color: "#4f8fe0" },
    { id: "robots/pill", name: "Pill", color: "#5cc8a8" },
    { id: "robots/visor", name: "Visor", color: "#d8475c", avoidColors: [AMBER] },
    { id: "robots/tread", name: "Tread", color: "#e6b93c" },
    { id: "robots/boom", name: "Boom", color: "#8f7be0" },
    { id: "robots/dish", name: "Dish", color: "#e8dcc6" },
    { id: "robots/twig", name: "Twig", color: "#ec7fae", avoidColors: [AMBER] },
    { id: "robots/dome", name: "Dome", color: "#2fa79b" },
    { id: "robots/dial", name: "Dial", color: "#ee7f6a" },
    { id: "robots/buzz", name: "Buzz", color: "#6cc3ea" },
    { id: "robots/pail", name: "Pail", color: "#6cb35a" },
    { id: "robots/hex", name: "Hex", color: "#93a4b8" },
    { id: "robots/tee", name: "Tee", color: "#5b77c9", avoidColors: [AMBER] },
    { id: "robots/kite", name: "Kite", color: "#b4cc46" },
    { id: "robots/claw", name: "Claw", color: "#c98a4b" },
  ],
  monsters: [
    { id: "monsters/duo", name: "Duo", color: "#cc9660" },
    { id: "monsters/fuzz", name: "Fuzz", color: "#f06fa0" },
    { id: "monsters/goo", name: "Goo", color: "#4cc9a0" },
    { id: "monsters/boo", name: "Boo", color: "#d9d6f0" },
    { id: "monsters/shroom", name: "Shroom", color: "#d9434f" },
    { id: "monsters/snoop", name: "Snoop", color: "#f2b84b" },
    { id: "monsters/yeti", name: "Yeti", color: "#6fa8dc" },
    { id: "monsters/ember", name: "Ember", color: "#f4703a", avoidColors: [AMBER, BROWN] },
    { id: "monsters/tusk", name: "Tusk", color: "#4fa3a5" },
    { id: "monsters/rex", name: "Rex", color: "#7180dc", avoidColors: [AMBER] },
    { id: "monsters/cactus", name: "Cactus", color: "#58a85c", avoidColors: [PINK] },
    { id: "monsters/storm", name: "Storm", color: "#8ea4cc", avoidColors: [AMBER] },
    { id: "monsters/zog", name: "Zog", color: "#9fdcea" },
    { id: "monsters/pebble", name: "Pebble", color: "#a39c94" },
    { id: "monsters/trio", name: "Trio", color: "#b9cf3f" },
    { id: "monsters/jack", name: "Jack", color: "#ef8b2c" },
  ],
  animals: [
    /** An amber cat looks like a fox at 16 px. */
    { id: "animals/cat", name: "Cat", color: "#8d93a8", avoidColors: [AMBER] },
    { id: "animals/owl", name: "Owl", color: "#a9764a" },
    { id: "animals/frog", name: "Frog", color: "#6cbf5a" },
    { id: "animals/axolotl", name: "Axolotl", color: "#f29bb4" },
    { id: "animals/bear", name: "Bear", color: "#b5784a" },
    { id: "animals/penguin", name: "Penguin", color: "#5377b8" },
    { id: "animals/rabbit", name: "Rabbit", color: "#e3d6cb" },
    { id: "animals/octopus", name: "Octopus", color: "#e8705c" },
    { id: "animals/elephant", name: "Elephant", color: "#8fa9c4" },
    { id: "animals/deer", name: "Deer", color: "#cf8a4f" },
    { id: "animals/sheep", name: "Sheep", color: "#efe8dc", avoidColors: [BROWN] },
    { id: "animals/dog", name: "Dog", color: "#d9a35c" },
    { id: "animals/lion", name: "Lion", color: "#eeb04a" },
    { id: "animals/hedgehog", name: "Hedgehog", color: "#8f6b58" },
    { id: "animals/parrot", name: "Parrot", color: "#35b08c" },
    { id: "animals/narwhal", name: "Narwhal", color: "#7aa7e6" },
  ],
  people: [
    { id: "people/graduate", name: "Graduate", color: "#4d63c9" },
    { id: "people/top-bun", name: "Top bun", color: "#e0607e", avoidColors: [BROWN] },
    { id: "people/beanie", name: "Beanie", color: "#4f9fd8" },
    { id: "people/afro", name: "Afro", color: "#f2b632" },
    { id: "people/headscarf", name: "Headscarf", color: "#3fa796", avoidColors: [BROWN] },
    { id: "people/flat-cap", name: "Flat cap", color: "#8c9a5b" },
    { id: "people/mohawk", name: "Mohawk", color: "#e0559c" },
    { id: "people/braids", name: "Braids", color: "#ef6a4c" },
    { id: "people/hard-hat", name: "Hard hat", color: "#f5a524", avoidColors: [BROWN] },
    { id: "people/headphones", name: "Headphones", color: "#5cc08a" },
    { id: "people/turban", name: "Turban", color: "#6c7fe0" },
    { id: "people/ball-cap", name: "Ball cap", color: "#d9493f" },
    { id: "people/silver-curls", name: "Silver curls", color: "#a86bd1" },
    { id: "people/chef", name: "Chef", color: "#ece7dc" },
    { id: "people/hood", name: "Rain hood", color: "#f4c534" },
    { id: "people/beret", name: "Beret", color: "#c8435a" },
  ],
  gadgets: [
    { id: "gadgets/telly", name: "Telly", color: "#2fa79b" },
    { id: "gadgets/bulb", name: "Bulb", color: "#f6c945" },
    { id: "gadgets/tape", name: "Tape", color: "#8674e6" },
    { id: "gadgets/kettle", name: "Kettle", color: "#58b07a" },
    { id: "gadgets/lens", name: "Lens", color: "#e878a8" },
    { id: "gadgets/rocket", name: "Rocket", color: "#7cc4ea", avoidColors: [PINK] },
    { id: "gadgets/toast", name: "Toast", color: "#f08a6c", avoidColors: [AMBER, BROWN] },
    { id: "gadgets/alarm", name: "Alarm", color: "#7fd1ae" },
    { id: "gadgets/floppy", name: "Floppy", color: "#5a6b9c" },
    { id: "gadgets/siren", name: "Siren", color: "#ece3d2" },
    { id: "gadgets/pocket", name: "Pocket", color: "#c4bfd0" },
    { id: "gadgets/cog", name: "Cog", color: "#c98a4b" },
  ],
} as const satisfies Readonly<Record<AvatarFamily, readonly CharacterEntry[]>>;

/** Normal sessions of a provider wear these on the map. No agent can choose them. */
export const RESERVED_CHARACTERS = [
  { id: "robots/orbit", name: "Orbit", color: "#f89a2b" },
  { id: "monsters/cyclops", name: "Cyclops", color: "#a86bc8" },
  { id: "people/straw-hat", name: "Straw hat", color: "#e8c26a" },
] as const satisfies readonly CharacterEntry[];

export const BODY_CATALOG = {
  outfits: [
    { id: "outfits/hoodie", name: "Hoodie", color: "#f0795b" },
    { id: "outfits/overalls", name: "Overalls", color: "#5b7fc4" },
    { id: "outfits/hero", name: "Hero", color: "#e4504f" },
    { id: "outfits/wizard", name: "Wizard", color: "#7d63d8" },
    { id: "outfits/knight", name: "Knight", color: "#4f9e8f" },
    { id: "outfits/dino", name: "Dino suit", color: "#6bbf59" },
    { id: "outfits/astronaut", name: "Astronaut", color: "#ff9d4d" },
    { id: "outfits/bee", name: "Bee", color: "#f6c63f" },
    { id: "outfits/diver", name: "Deep diver", color: "#c9955c" },
    { id: "outfits/ninja", name: "Ninja", color: "#666f9c" },
    { id: "outfits/skater", name: "Skater", color: "#ee6f9e" },
    { id: "outfits/king", name: "King", color: "#b8487f" },
  ],
  rides: [
    { id: "rides/saucer", name: "Saucer", color: "#9a7fe0" },
    { id: "rides/walker", name: "Walker", color: "#f2a93b" },
    { id: "rides/duck", name: "Duck float", color: "#f7cf4a" },
    { id: "rides/rocket", name: "Rocket", color: "#e9574f" },
    { id: "rides/submarine", name: "Submarine", color: "#4f8fe0" },
    { id: "rides/rover", name: "Moon rover", color: "#6fb565" },
    { id: "rides/unicycle", name: "Unicycle", color: "#e86fa6" },
  ],
  odd: [
    { id: "odd/box", name: "Cardboard box", color: "#d3a06a" },
    { id: "odd/pot", name: "Flower pot", color: "#d9734e" },
    { id: "odd/snail", name: "Snail", color: "#e58fb0" },
    { id: "odd/ghost", name: "Ghost", color: "#dfe3f7" },
    { id: "odd/spring", name: "Jack in the box", color: "#3fa7a0" },
    { id: "odd/teacup", name: "Teacup", color: "#8fb8e8" },
    { id: "odd/cloud", name: "Cloud", color: "#dce8f8" },
    { id: "odd/crab", name: "Crab", color: "#ef7a4c" },
    { id: "odd/cone", name: "Ice cream cone", color: "#f59ab5" },
  ],
} as const satisfies Readonly<Record<BodyGroup, readonly BodyEntry[]>>;

export type CatalogCharacterId = (typeof CHARACTER_CATALOG)[AvatarFamily][number]["id"];
export type CatalogBodyId = (typeof BODY_CATALOG)[BodyGroup][number]["id"];

/**
 * The bodies that a name can give, sorted. This list is frozen: a change gives another body to the
 * agents that never chose one. A new body goes only into `BODY_CATALOG`.
 */
export const DEFAULT_BODY_IDS_V1 = [
  "odd/box",
  "odd/cloud",
  "odd/cone",
  "odd/crab",
  "odd/ghost",
  "odd/pot",
  "odd/snail",
  "odd/spring",
  "odd/teacup",
  "outfits/astronaut",
  "outfits/bee",
  "outfits/dino",
  "outfits/diver",
  "outfits/hero",
  "outfits/hoodie",
  "outfits/king",
  "outfits/knight",
  "outfits/ninja",
  "outfits/overalls",
  "outfits/skater",
  "outfits/wizard",
  "rides/duck",
  "rides/rocket",
  "rides/rover",
  "rides/saucer",
  "rides/submarine",
  "rides/unicycle",
  "rides/walker",
] as const satisfies readonly CatalogBodyId[];

/** FNV-1a, 32 bits. */
const FNV_OFFSET = 0x811c9dc5;
const FNV_PRIME = 0x01000193;

/**
 * The body of an agent that never chose one: the FNV-1a hash of its name in UTF-8, on the frozen
 * list. The daemon computes the same result.
 */
export function bodyIdForName(name: string): CatalogBodyId {
  let hash = FNV_OFFSET;
  for (const byte of new TextEncoder().encode(name)) hash = Math.imul(hash ^ byte, FNV_PRIME);
  return DEFAULT_BODY_IDS_V1[(hash >>> 0) % DEFAULT_BODY_IDS_V1.length]!;
}
