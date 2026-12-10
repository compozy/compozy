/** The marks a Filter option wears: the provider's logo, or the agent's face. */
import { KindIcon, providerKindIconRegistry, type FilterOption } from "@compozy/ui";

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

/**
 * A chip's values, named: one or two labels in full, then "+N". The marks of the first two lead,
 * so a chip reads "Model is Opus 5.5, GPT-6.2 Sol" instead of "2 selected".
 */
export function ChipValues({
  values,
  options,
}: {
  values: readonly string[];
  options: readonly FilterOption<string>[];
}) {
  const picked = values
    .map(value => options.find(option => option.value === value))
    .filter((option): option is FilterOption<string> => option !== undefined);
  const shown = picked.slice(0, 2);
  const rest = picked.length - shown.length;
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <span className="flex shrink-0 items-center gap-0.5">
        {shown.map(option => (
          <span
            className="grid size-3 shrink-0 place-items-center overflow-hidden *:size-3!"
            key={option.value}
          >
            {option.icon}
          </span>
        ))}
      </span>
      <span className="max-w-36 truncate">
        {shown.length === 0 ? "Select" : shown.map(option => option.label).join(", ")}
      </span>
      {rest > 0 ? <span className="shrink-0 text-subtle tabular-nums">+{rest}</span> : null}
    </span>
  );
}
