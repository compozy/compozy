/** The colors of skin and hair, and the line around them. */
import type { CharacterTones } from "../../contract";

export interface On {
  tones: CharacterTones;
  small: boolean;
}

/** Skin and hair have a brown line with some of the color. A line in the full color looks like a mask. */
export function peopleOn({ tones, small }: On): On {
  return {
    small,
    tones: { ...tones, ink: `color-mix(in oklab, ${tones.ink} 40%, ${LINE_BROWN})` },
  };
}

const LINE_BROWN = "#523a33";

export interface Skin {
  base: string;
  shade: string;
  cheek: string;
}

export const SKIN = {
  porcelain: { base: "#ffe0c7", shade: "#f2bd9b", cheek: "#f7a88f" },
  peach: { base: "#ffcf9f", shade: "#eea873", cheek: "#f59a76" },
  sand: { base: "#eebb86", shade: "#d29560", cheek: "#dd8659" },
  honey: { base: "#d3945c", shade: "#b27343", cheek: "#bd6c42" },
  umber: { base: "#b0744a", shade: "#8d5735", cheek: "#985035" },
  cocoa: { base: "#a06443", shade: "#7d482d", cheek: "#87432f" },
} as const satisfies Record<string, Skin>;

export const HAIR = {
  black: { base: "#54434c", shade: "#3c2e36" },
  brown: { base: "#7d4a2b", shade: "#5f3520" },
  ginger: { base: "#e07b3c", shade: "#bb5a27" },
  blond: { base: "#f3c563", shade: "#d79c3f" },
  silver: { base: "#e6e8ec", shade: "#bdc3cd" },
} as const;
