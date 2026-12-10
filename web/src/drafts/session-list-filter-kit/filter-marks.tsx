/** The marks a Filter option wears: the provider's logo, or the agent's face. */
import { KindIcon, providerKindIconRegistry } from "@compozy/ui";

import { AgentMark } from "@/systems/agent/components/agent-mark";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";

export function ProviderMark({ provider }: { provider: string }) {
  return (
    <KindIcon
      className="size-3.5 shrink-0"
      kind={provider}
      registry={providerKindIconRegistry}
      size="sm"
    />
  );
}

export function AgentOptionMark({ name }: { name: string }) {
  const agent = useAgentIdentityView(name);
  return <AgentMark appearance={agent.appearance} label={agent.label} quietIdle size={16} />;
}
