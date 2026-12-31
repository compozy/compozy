import {
  AA_TEXT_CONTRAST,
  IDENTITY_SURFACE_VALUES,
  contrastRatio,
  formatHexColor,
  mixColors,
  parseHexColor,
  type AgentAvatarAppearance,
  type Rgb,
} from "@compozy/client-core/identity";
import { agentAvatarColor } from "@compozy/ui";

const FALLBACK_WRITER_INK = "var(--color-fg)";
/** Minimum sRGB channel spread for a face color to carry visible tint instead of graying out. */
const MIN_TINT_SPREAD = 20;
const MAX_COLOR_SHARE = 66;
const MIN_COLOR_SHARE = 20;
const COLOR_SHARE_STEP = 2;

// Drawer surfaces and `--color-fg` per theme (`packages/ui/src/tokens.css`, `tokens-light.css`).
// Dark uses `IDENTITY_SURFACE_VALUES.dark` (#1a1a1a), which is strictly stricter than `--color-canvas` (#131313).
const THEME_PAIRS: readonly { bg: Rgb; fg: Rgb }[] = [
  { bg: parseHexColor(IDENTITY_SURFACE_VALUES.dark)!, fg: parseHexColor("#ececec")! },
  { bg: parseHexColor(IDENTITY_SURFACE_VALUES.light)!, fg: parseHexColor("#1a1a1a")! },
];

function isChromatic(rgb: Rgb): boolean {
  return Math.max(rgb.r, rgb.g, rgb.b) - Math.min(rgb.r, rgb.g, rgb.b) >= MIN_TINT_SPREAD;
}

function quantize(rgb: Rgb): Rgb {
  return parseHexColor(formatHexColor(rgb))!;
}

function accessibleColorShare(rgb: Rgb): number | null {
  for (let share = MAX_COLOR_SHARE; share >= MIN_COLOR_SHARE; share -= COLOR_SHARE_STEP) {
    const fgWeight = 1 - share / 100;
    const passesBothThemes = THEME_PAIRS.every(({ bg, fg }) => {
      const mixed = quantize(mixColors(rgb, fg, fgWeight));
      return contrastRatio(mixed, bg) >= AA_TEXT_CONTRAST;
    });
    if (passesBothThemes) return share;
  }
  return null;
}

/**
 * The writer's name color in the messages drawer: the agent face's color mixed in sRGB with
 * `--color-fg` at the highest share (up to 66%) that meets WCAG AA (4.5:1) in both themes,
 * or `--color-fg` when the face is neutral, absent, or cannot reach 4.5:1 with visible tint.
 */
export function agentMessageWriterInk(
  appearance: AgentAvatarAppearance | null | undefined
): string {
  if (!appearance) return FALLBACK_WRITER_INK;
  const color = agentAvatarColor(appearance);
  const rgb = color ? parseHexColor(color) : null;
  if (!rgb || !isChromatic(rgb)) return FALLBACK_WRITER_INK;
  const share = accessibleColorShare(rgb);
  if (share === null) return FALLBACK_WRITER_INK;
  return `color-mix(in srgb, ${formatHexColor(rgb)} ${share}%, var(--color-fg))`;
}
