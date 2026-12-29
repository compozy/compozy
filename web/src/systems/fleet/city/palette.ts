/** One calm hue for each computer. `night` is a computer that does not answer. */
import type { FleetComputer, FleetSession } from "../contract";
import { pick } from "./stable";

const TONES = ["slate", "brick", "cocoa", "teal", "sage", "sand", "stone", "mauve"] as const;
/** Chosen so the usual ids get hues that are far from each other. */
const TONE_SEED = 237;

export type Tone = (typeof TONES)[number] | "night";

export function toneOf(computerId: string): Tone {
  return pick(TONES, computerId, TONE_SEED);
}

export function groundTone({ id, link }: FleetComputer): Tone {
  return link === "online" ? toneOf(id) : "night";
}

export function buildingTone({ computerId, state }: FleetSession): Tone {
  return state === "asleep" ? "night" : toneOf(computerId);
}
