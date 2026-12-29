/**
 * The ground that trees and rocks can use. The label of a computer stands above its island. In the
 * layout the empty lower corners of a place are free ground, so the label of a neighbor can stand
 * there, and no tree or rock of this island goes there.
 */
import type { PlacePlan } from "../contract";
import { outlineOf, type Shape } from "../layout/convex";
import { bodyOf } from "../layout/footprint";
import type { Rect } from "../stage/camera";
import { SPRITES, type SpriteName } from "./art";
import { metrics } from "./geometry";

/** Pixels from the top corner of the floor up to the label, when no taller art is behind it. */
export const LABEL_RISE = 60;

/** Trees have a shadow. These are the rocks, and two tall things that count as a tree. */
const SOLID: ReadonlySet<SpriteName> = new Set([
  "boulder",
  "cactus",
  "crystals",
  "ice-spikes",
  "sailboat",
  "sea-rocks",
  "stones",
]);

export const isTreeOrRock = (sprite: SpriteName) => SPRITES[sprite].shade > 0 || SOLID.has(sprite);

/** The outline that the layout keeps for this place alone, and the water beside its back sides. */
export function looseGround({ width, depth }: PlacePlan, bounds: Rect): Shape {
  return outlineOf([
    ...bodyOf(width, depth, metrics),
    { x: bounds.x, y: bounds.y },
    { x: bounds.x + bounds.width, y: bounds.y },
  ]);
}
