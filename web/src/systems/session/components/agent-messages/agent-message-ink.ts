import type { AgentAvatarAppearance } from "@compozy/client-core/identity";
import { characterEntryOf } from "@compozy/ui/agent-looks";

/**
 * The writer's name color in the messages drawer: the agent face's color mixed with `--color-fg`
 * for contrast, or `--color-fg-2` when the face has no color.
 */
export function agentMessageWriterInk(
  appearance: AgentAvatarAppearance | null | undefined
): string {
  if (!appearance) return "var(--color-fg-2)";
  const color =
    appearance.avatar === "character"
      ? (appearance.color ?? characterEntryOf(appearance.character)?.color)
      : appearance.color;
  return color ? `color-mix(in oklab, ${color} 66%, var(--color-fg))` : "var(--color-fg-2)";
}
