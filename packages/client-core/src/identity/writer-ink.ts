import {
  AA_TEXT_CONTRAST,
  contrastRatio,
  formatHexColor,
  mixColors,
  parseHexColor,
  type Rgb,
} from "./contrast";
import { IDENTITY_SURFACE_VALUES, type IdentityTheme } from "./identity-palette";

/** Minimum sRGB channel spread for a face color to carry visible tint instead of graying out. */
const MIN_TINT_SPREAD = 20;
const MAX_COLOR_SHARE = 66;
const MIN_COLOR_SHARE = 20;
const COLOR_SHARE_STEP = 2;

/** `--color-fg` of each theme (`packages/ui/src/tokens.css`, `tokens-light.css`). */
const FOREGROUND: Record<IdentityTheme, Rgb> = {
  dark: parseHexColor("#ececec")!,
  light: parseHexColor("#1a1a1a")!,
};

// Dark uses `IDENTITY_SURFACE_VALUES.dark` (#1a1a1a), which is strictly stricter than `--color-canvas` (#131313).
const THEME_PAIRS: readonly { bg: Rgb; fg: Rgb }[] = [
  { bg: parseHexColor(IDENTITY_SURFACE_VALUES.dark)!, fg: FOREGROUND.dark },
  { bg: parseHexColor(IDENTITY_SURFACE_VALUES.light)!, fg: FOREGROUND.light },
];

function isChromatic(rgb: Rgb): boolean {
  return Math.max(rgb.r, rgb.g, rgb.b) - Math.min(rgb.r, rgb.g, rgb.b) >= MIN_TINT_SPREAD;
}

function mixedInk(rgb: Rgb, fg: Rgb, share: number): string {
  return formatHexColor(mixColors(rgb, fg, 1 - share / 100));
}

/**
 * How much of a face color the name of a writer can have. The share is the highest one, up to 66%,
 * that meets WCAG AA (4.5:1) with the text color in both themes. Null when the color is neutral
 * or cannot reach 4.5:1 with visible tint.
 */
export function writerInkShare(color: string | undefined): { color: string; share: number } | null {
  const rgb = color ? parseHexColor(color) : null;
  if (!rgb || !isChromatic(rgb)) return null;
  for (let share = MAX_COLOR_SHARE; share >= MIN_COLOR_SHARE; share -= COLOR_SHARE_STEP) {
    const passesBothThemes = THEME_PAIRS.every(
      ({ bg, fg }) =>
        contrastRatio(parseHexColor(mixedInk(rgb, fg, share))!, bg) >= AA_TEXT_CONTRAST
    );
    if (passesBothThemes) return { color: formatHexColor(rgb), share };
  }
  return null;
}

/** The same ink as one color, for an app without `color-mix`. Null means the text color. */
export function writerInk(color: string | undefined, theme: IdentityTheme): string | null {
  const ink = writerInkShare(color);
  return ink && mixedInk(parseHexColor(ink.color)!, FOREGROUND[theme], ink.share);
}
