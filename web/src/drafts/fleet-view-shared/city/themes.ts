/** What each city is about. The theme follows the hue, so two computers never share both. */
import type { PropName } from "./prop-boxes";
import { toneOf, type Tone } from "./palette";
import type { HEROES, STRIPS } from "./zones-wide";
import type { NOOKS } from "./zones-nook";
import type { SQUARES } from "./zones-square";

export type HeroName = keyof typeof HEROES;
export type SquareName = keyof typeof SQUARES;
export type StripName = keyof typeof STRIPS;
export type NookName = keyof typeof NOOKS;
export type Paving = "slab" | "cobble" | "plank" | "tile";

export interface CityTheme {
  paving: Paving;
  hero: HeroName;
  /** The zones that tell the subject. They come first. */
  squares: readonly SquareName[];
  strips: readonly StripName[];
  nooks: readonly NookName[];
  trees: readonly PropName[];
  /** Small things along the curb. */
  curb: readonly PropName[];
  /** Things against a wall. */
  walls: readonly PropName[];
  roofs: readonly PropName[];
  parked: readonly PropName[];
  /** The one that drives. `tram` also gets rails. */
  traffic: PropName;
}

const STREET: readonly PropName[] = ["lamp", "hydrant", "bin", "mailbox", "bench-u"];
const WALLS: readonly PropName[] = ["bins-u", "crates", "bike-u", "planter-u", "sandwich-u"];

const THEMES: Readonly<Record<Exclude<Tone, "night">, CityTheme>> = {
  slate: {
    paving: "slab",
    hero: "station",
    squares: ["foodtruck", "parking", "fountain"],
    strips: ["platform", "bays"],
    nooks: ["stop", "news", "bikes"],
    trees: ["tree-round", "tree-small", "tree-slim"],
    curb: ["clockpost", "lamp-twin", "newsbox", "signal", "bench-u", "bin"],
    walls: ["bikes-u", "newsbox", "bins-u", "scooter-u", "sandwich-u", "planter-u"],
    roofs: ["roof-ac", "roof-vents", "roof-aerial", "roof-solar", "roof-birds", "roof-skylight"],
    parked: ["car-slate-u", "car-teal-u", "car-cream-u", "van-u", "car-mauve-u"],
    traffic: "tram-u",
  },
  brick: {
    paving: "cobble",
    hero: "market",
    squares: ["fountain", "stalls", "foodtruck"],
    strips: ["arcade", "cafe"],
    nooks: ["tables", "phone", "news"],
    trees: ["tree-round", "tree-slim", "tree-round"],
    curb: ["phonebox", "lamp", "bench-u", "pigeons", "hydrant", "mailbox"],
    walls: ["sandwich-u", "crates", "planter-u", "barrels", "bike-u", "newsbox", "flowers"],
    roofs: ["roof-tank2", "roof-laundry", "roof-garden", "roof-deck", "roof-chimney", "roof-birds"],
    parked: ["car-red-u", "car-teal-u", "van-u", "car-slate-u", "car-cream-u"],
    traffic: "car-teal-u",
  },
  cocoa: {
    paving: "slab",
    hero: "site",
    squares: ["crane", "shell", "dig", "depot", "tank"],
    strips: ["yard", "bays"],
    nooks: ["repair", "woodpile", "stop"],
    trees: ["tree-pine", "tree-small", "tree-round"],
    curb: ["cone", "barrier-u", "lamp", "hydrant", "crates", "cone"],
    walls: ["crates", "barrels", "logs-u", "bins-u", "pipes-u", "bike-u"],
    roofs: ["roof-tank2", "roof-ac", "roof-vents", "roof-skylight", "roof-aerial", "roof-chimney"],
    parked: ["van-u", "car-slate-u", "car-red-u", "car-teal-u"],
    traffic: "van-u",
  },
  teal: {
    paving: "plank",
    hero: "harbor",
    squares: ["marina", "lighthouse", "picnic"],
    strips: ["canal", "avenue"],
    nooks: ["beach", "rockery", "tables"],
    trees: ["tree-pine", "tree-round", "tree-small"],
    curb: ["lamp-twin", "bench-u", "barrels", "rocks", "pigeons", "mailbox"],
    walls: ["barrels", "crates", "rowboat-u", "bike-u", "parasol-teal", "planter-u"],
    roofs: ["roof-deck", "roof-birds", "roof-tank2", "roof-aerial", "roof-pots", "roof-solar"],
    parked: ["car-cream-u", "car-teal-u", "van-u", "car-red-u", "car-slate-u"],
    traffic: "car-red-u",
  },
  sage: {
    paving: "tile",
    hero: "park",
    squares: ["greenhouse", "allotment", "pond", "gazebo"],
    strips: ["beds", "avenue"],
    nooks: ["bees", "garden", "woodpile"],
    trees: ["tree-oak", "tree-blossom", "tree-round", "tree-small"],
    curb: ["flowers", "bench-u", "lamp", "bush", "hydrant", "planter-u"],
    walls: ["planter-u", "flowers", "bush", "bike-u", "bins-u", "logs-u"],
    roofs: ["roof-garden", "roof-pots", "roof-solar", "roof-coop", "roof-skylight", "roof-garden"],
    parked: ["car-teal-u", "car-cream-u", "car-mauve-u", "car-slate-u", "car-red-u"],
    traffic: "car-cream-u",
  },
  sand: {
    paving: "cobble",
    hero: "oldtown",
    squares: ["clock", "terrace", "well", "statue"],
    strips: ["cafe", "hedges"],
    nooks: ["phone", "garden", "supper"],
    trees: ["tree-slim", "tree-slim", "tree-round"],
    curb: ["lamp", "bench-u", "planter-u", "pigeons", "flowers", "phonebox"],
    walls: ["planter-u", "flowers", "barrels", "bike-u", "crates", "cat", "sandwich-u"],
    roofs: ["roof-laundry", "roof-chimney", "roof-coop", "roof-pots", "roof-birds", "roof-garden"],
    parked: ["car-red-u", "car-cream-u", "car-slate-u", "car-teal-u", "van-u"],
    traffic: "car-slate-u",
  },
  stone: {
    paving: "tile",
    hero: "sports",
    squares: ["hoops", "playground", "picnic", "cottage"],
    strips: ["stands", "rack"],
    nooks: ["bikes", "supper", "stop"],
    trees: ["tree-round", "tree-small", "tree-pine"],
    curb: [...STREET, "newsbox", "ball"],
    walls: [...WALLS, "scooter-u", "bikes-u"],
    roofs: ["roof-ac", "roof-solar", "roof-skylight", "roof-deck", "roof-vents", "roof-pots"],
    parked: ["car-teal-u", "van-u", "car-red-u", "car-mauve-u"],
    traffic: "car-mauve-u",
  },
  mauve: {
    paving: "slab",
    hero: "fair",
    squares: ["ferris", "tent", "carousel", "stalls"],
    strips: ["arcade", "hedges"],
    nooks: ["garden", "tables", "news"],
    trees: ["tree-blossom", "tree-round", "tree-blossom"],
    curb: ["balloons", "lamp-twin", "bench-u", "bin", "flowers", "pigeons"],
    walls: ["planter-u", "bike-u", "sandwich-u", "parasol", "flowers", "crates"],
    roofs: ["roof-deck", "roof-garden", "roof-pots", "roof-vents", "roof-laundry", "roof-birds"],
    parked: ["car-mauve-u", "car-cream-u", "car-teal-u", "van-u", "car-slate-u"],
    traffic: "car-cream-u",
  },
};

/** Every city can also have these, after its own zones. */
export const COMMON_SQUARES: readonly SquareName[] = [
  "pond",
  "bluehouse",
  "picnic",
  "orchard",
  "playground",
  "grove",
  "cottage",
  "statue",
  "parking",
  "gazebo",
  "hoops",
  "well",
  "allotment",
];
export const COMMON_STRIPS: readonly StripName[] = ["avenue", "rack", "cafe", "bays", "hedges"];
export const COMMON_NOOKS: readonly NookName[] = [
  "garden",
  "tables",
  "phone",
  "rockery",
  "bikes",
  "news",
  "supper",
  "bees",
  "stop",
];

export function themeOf(computerId: string): CityTheme {
  return THEMES[toneOf(computerId) as Exclude<Tone, "night">];
}
