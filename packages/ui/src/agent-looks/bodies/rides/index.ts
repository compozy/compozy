/** Machines that the head drives. */
import type { BodyDefinition } from "../contract";
import { rocket, saucer, rover, unicycle, walker, duck, submarine } from "./definitions";

export const RIDES: readonly BodyDefinition[] = [
  saucer,
  walker,
  duck,
  rocket,
  submarine,
  rover,
  unicycle,
];
