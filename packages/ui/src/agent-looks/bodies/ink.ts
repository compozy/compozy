/** The outline and the fixed colors of the body drawings. */
import type { CharacterTones } from "../contract";
import { tonesOf } from "../library/tones";

export const INK = "#2b1a1a";
export const LINE = 5;
const THIN = 3.5;

/** Fixed colors keep the dark outline of the map. */
export const fixed = (color: string): CharacterTones => ({ ...tonesOf(color), ink: INK });
export const onMap = (tones: CharacterTones): CharacterTones => ({ ...tones, ink: INK });

/** The shaded side of a color: the inside of a hood or a collar. */
export const inside = (tones: CharacterTones): CharacterTones => ({ ...tones, base: tones.dark });
export const STEEL = fixed("#c3cad6");
export const DARK_STEEL = fixed("#6d7689");
export const WHITE = fixed("#f3efe6");
export const GOLD = fixed("#f2bd4b");
export const WOOD = fixed("#c08a55");
export const DENIM = fixed("#5b7fc4");
export const GLOVE = fixed("#fff3df");
export const LEAF = fixed("#63b56a");

export const line = {
  fill: "none",
  stroke: INK,
  strokeWidth: LINE,
  strokeLinecap: "round",
  strokeLinejoin: "round",
} as const;

export const thin = { ...line, strokeWidth: THIN } as const;
