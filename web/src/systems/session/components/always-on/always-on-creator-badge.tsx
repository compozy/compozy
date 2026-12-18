import { AgentMark } from "@/systems/agent/components/agent-mark";
import { agentAvatarAppearance, type AgentInstancePayload } from "@/systems/agent";

/** Spawned sessions stay ordinary rows and cards, with who started them. */
export function AlwaysOnCreatorBadge({
  creator,
  surface = "ring-sunken",
}: {
  creator: AgentInstancePayload;
  surface?: string;
}) {
  return (
    <AgentMark
      appearance={agentAvatarAppearance(creator.resolved_appearance, creator.agent_name)}
      data-testid="always-on-creator-badge"
      label={`Started by ${creator.label}`}
      quietIdle
      size={16}
      surfaceClassName={surface}
    />
  );
}
