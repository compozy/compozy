import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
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
  const locale = useLocale();

  return (
    <AgentMark
      appearance={agentAvatarAppearance(creator.resolved_appearance, creator.agent_name)}
      data-testid="always-on-creator-badge"
      label={m.session_background_started_by_label({ label: creator.label }, { locale })}
      quietIdle
      size={16}
      surfaceClassName={surface}
    />
  );
}
