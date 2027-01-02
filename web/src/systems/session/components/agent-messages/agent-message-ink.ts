import { writerInkShare, type AgentAvatarAppearance } from "@compozy/client-core/identity";
import { agentAvatarColor } from "@compozy/ui";

/**
 * The writer's name color in the messages drawer: the agent face's color mixed in sRGB with
 * `--color-fg`, or `--color-fg` when the face has no color that stays legible in both themes.
 */
export function agentMessageWriterInk(
  appearance: AgentAvatarAppearance | null | undefined
): string {
  const ink = appearance ? writerInkShare(agentAvatarColor(appearance)) : null;
  if (!ink) return "var(--color-fg)";
  return `color-mix(in srgb, ${ink.color} ${ink.share}%, var(--color-fg))`;
}
