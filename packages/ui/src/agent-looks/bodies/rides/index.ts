/** Machines that the head drives. */
import type { BodyArtOf } from "../contract";
import { rocket, saucer, rover, unicycle, walker, duck, submarine } from "./definitions";

export const RIDES: BodyArtOf<"rides"> = {
  "rides/saucer": saucer,
  "rides/walker": walker,
  "rides/duck": duck,
  "rides/rocket": rocket,
  "rides/submarine": submarine,
  "rides/rover": rover,
  "rides/unicycle": unicycle,
};
