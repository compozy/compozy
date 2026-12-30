import { parseHexColor, type AgentAvatarAppearance } from "@compozy/client-core/identity";
import { agentAvatarColor } from "@compozy/ui";

const FALLBACK_WRITER_INK = "var(--color-fg)";
/** Minimum sRGB channel spread for a face color to carry visible tint instead of graying out. */
const MIN_TINT_SPREAD = 20;

function isChromaticHex(color: string): boolean {
  const rgb = parseHexColor(color);
  if (!rgb) return false;
  return Math.max(rgb.r, rgb.g, rgb.b) - Math.min(rgb.r, rgb.g, rgb.b) >= MIN_TINT_SPREAD;
}

/**
 * The writer's name color in the messages drawer: the agent face's color mixed with `--color-fg`
 * for contrast in both themes, or `--color-fg` when the face is neutral or absent so the writer
 * never reads weaker than the `text-fg-2` reader.
 */
export function agentMessageWriterInk(
  appearance: AgentAvatarAppearance | null | undefined
): string {
  if (!appearance) return FALLBACK_WRITER_INK;
  const color = agentAvatarColor(appearance);
  return color && isChromaticHex(color)
    ? `color-mix(in oklab, ${color} 66%, var(--color-fg))`
    : FALLBACK_WRITER_INK;
}
