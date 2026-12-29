/** Things that are not a body, and carry a head all the same. */
import type { BodyArtOf } from "../contract";
import { cone, teacup, box, pot, spring, cloud, crab, ghost, snail } from "./definitions";

export const ODD: BodyArtOf<"odd"> = {
  "odd/box": box,
  "odd/pot": pot,
  "odd/snail": snail,
  "odd/ghost": ghost,
  "odd/spring": spring,
  "odd/teacup": teacup,
  "odd/cloud": cloud,
  "odd/crab": crab,
  "odd/cone": cone,
};
