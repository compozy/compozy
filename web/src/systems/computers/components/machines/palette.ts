/** Colors of the machine drawings. They belong to the art, like the ones of the characters. */
export const INK = "#2b1a1a";

export const METAL = {
  light: "#f1f2f6",
  base: "#d3d7e0",
  shade: "#a9b0c0",
  deep: "#79819a",
} as const;
export const SLATE = {
  light: "#8e99b6",
  base: "#66718f",
  shade: "#4b546e",
  deep: "#343b50",
} as const;
export const ROSE = { light: "#ffc3cb", base: "#f28f9f", shade: "#cf6b80" } as const;
export const SKY = { light: "#f7faff", base: "#d6e4fb", shade: "#a9c1ea" } as const;

/** What a screen shows while its computer answers. */
export const SCREEN = {
  violet: "#6a5be0",
  orchid: "#c46be6",
  peach: "#ff9f8a",
  sea: "#2f7fb8",
  leaf: "#58b98b",
  night: "#26304d",
  text: "#8ff0b0",
  words: "#c9d6f5",
} as const;

export const GLASS = "#2a2440";
export const FAN = "#ff6fb5";
export const LAMP = "#58d68d";

/** A screen and a lamp without power. */
export const OFF = { screen: "#3d4152", lamp: "#7b8296" } as const;
