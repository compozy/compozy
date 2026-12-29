/**
 * The words of a zone: a ready piece of city with its ground and its things. A zone uses grid units
 * from its own back corner, and it can turn: then its two sides change places.
 */
import type { PropName } from "./prop-boxes";

export type Surface =
  | "lawn"
  | "meadow"
  | "path"
  | "stone"
  | "cobble"
  | "water"
  | "soil"
  | "sand"
  | "asphalt"
  | "court";

/** Flat paint on the ground. Later patches cover earlier ones. */
export type Patch =
  | { shape: "lot"; fill: Surface; box: readonly [u: number, v: number, w: number, d: number] }
  | { shape: "disc"; fill: Surface; at: readonly [u: number, v: number]; radius: number }
  /** A way with round ends, in world pixels wide. */
  | { shape: "way"; fill: Surface; points: readonly (readonly [number, number])[]; width: number }
  /** Thin painted lines. */
  | { shape: "marks"; lines: readonly (readonly (readonly [number, number])[])[] }
  | { shape: "ring"; at: readonly [u: number, v: number]; radius: number };

export type Motion = "spin" | "bob" | "hoist";

export interface Thing {
  name: PropName;
  u: number;
  v: number;
  /** The zone has no sense without it, and the far view shows it. */
  main?: boolean;
  /** Also shows in the far view. */
  tall?: boolean;
  /** World pixels above the ground. */
  up?: number;
  motion?: Motion;
}

export interface ZonePlan {
  width: number;
  depth: number;
  ground: readonly Patch[];
  things: readonly Thing[];
}

export const lot = (fill: Surface, u: number, v: number, w: number, d: number): Patch => ({
  shape: "lot",
  fill,
  box: [u, v, w, d],
});
export const disc = (fill: Surface, u: number, v: number, radius: number): Patch => ({
  shape: "disc",
  fill,
  at: [u, v],
  radius,
});
export const way = (fill: Surface, width: number, ...points: [number, number][]): Patch => ({
  shape: "way",
  fill,
  width,
  points,
});
export const marks = (...lines: [number, number][][]): Patch => ({ shape: "marks", lines });
export const ring = (u: number, v: number, radius: number): Patch => ({
  shape: "ring",
  at: [u, v],
  radius,
});
export const thing = (name: PropName, u: number, v: number, more: Partial<Thing> = {}): Thing => ({
  name,
  u,
  v,
  ...more,
});
/** A thing that makes the zone. */
export const main = (name: PropName, u: number, v: number, more: Partial<Thing> = {}): Thing =>
  thing(name, u, v, { main: true, tall: true, ...more });
/** A tree or another high thing that the far view shows too. */
export const tall = (name: PropName, u: number, v: number): Thing =>
  thing(name, u, v, { tall: true });

/** The closed line around a lot. */
export const frame = (u: number, v: number, w: number, d: number): [number, number][] => [
  [u, v],
  [u + w, v],
  [u + w, v + d],
  [u, v + d],
  [u, v],
];

const TURNED = /-(u|v)$/;

/** The same thing along the other side. Its file has the correct light. */
export function turnName(name: PropName): PropName {
  return name.replace(TURNED, (_, side: string) => (side === "u" ? "-v" : "-u")) as PropName;
}
