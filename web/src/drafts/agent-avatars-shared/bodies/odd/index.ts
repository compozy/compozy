/** Things that are not a body, and carry a head all the same. */
import type { BodyDefinition } from "../contract";
import { cone, teacup, box, pot, spring, cloud, crab, ghost, snail } from "./definitions";

export const ODD: readonly BodyDefinition[] = [
  box,
  pot,
  snail,
  ghost,
  spring,
  teacup,
  cloud,
  crab,
  cone,
];
