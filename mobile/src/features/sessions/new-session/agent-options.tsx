import * as m from "@compozy/i18n/messages/mobile_new_session";
import { useLocale } from "@compozy/i18n/react";
import Check from "lucide-react-native/icons/check";
import { useState } from "react";
import { Pressable, View } from "react-native";

import { AgentFace, Icon, ProviderMark, Skeleton, Text } from "@/components/ui";
import { runtimeModelLabel } from "@/data/session-runtime";
import type { SessionAgentOption } from "@/data/sessions";
import { haptic } from "@/lib/haptics";
import { cn } from "@/lib/cn";

/** Rows before "Show all". One more agent shows as itself and not behind a button. */
const SHORT_LIST = 6;

export interface AgentOptionsProps {
  agents: readonly SessionAgentOption[];
  selected: string | null;
  disabled: boolean;
  onSelect(name: string): void;
}

/** The first agents, with the selected one always in view. */
function shortList(agents: readonly SessionAgentOption[], selected: string | null) {
  if (agents.length <= SHORT_LIST + 1) return agents;
  const first = agents.slice(0, SHORT_LIST);
  const picked = agents.find(({ name }) => name === selected);
  return !picked || first.includes(picked) ? first : [picked, ...first.slice(0, -1)];
}

/** One agent for the session, with what it runs. */
export function AgentOptions({ agents, selected, disabled, onSelect }: AgentOptionsProps) {
  const locale = useLocale();
  // The selection at the first render sets the order. A tap must not move the rows.
  const [short] = useState(() => shortList(agents, selected));
  const [all, setAll] = useState(false);
  const rows = all ? agents : short;
  return (
    <View className="px-2.5" accessibilityRole="radiogroup">
      {rows.map(agent => (
        <AgentOption
          key={agent.name}
          agent={agent}
          selected={agent.name === selected}
          disabled={disabled}
          onPress={() => {
            haptic("selection");
            onSelect(agent.name);
          }}
        />
      ))}
      {rows.length < agents.length && (
        <Pressable
          className="min-h-11 justify-center rounded-lg px-2.5 active:bg-surface-2"
          accessibilityRole="button"
          onPress={() => setAll(true)}
        >
          <Text variant="callout" tone="muted" weight="medium">
            {m.mobile_new_session_show_all_agents({ count: agents.length }, { locale })}
          </Text>
        </Pressable>
      )}
    </View>
  );
}

function AgentOption({
  agent,
  selected,
  disabled,
  onPress,
}: {
  agent: SessionAgentOption;
  selected: boolean;
  disabled: boolean;
  onPress(): void;
}) {
  const { displayName, name, appearance, provider, model, reasoningEffort } = agent;
  const runtime =
    runtimeModelLabel({
      provider: provider ?? "",
      model: model ?? undefined,
      reasoning_effort: reasoningEffort ?? undefined,
    }) || provider;
  return (
    <Pressable
      className={cn(
        "min-h-14 flex-row items-center gap-3.25 rounded-lg px-2.5 py-2",
        selected ? "bg-selected" : "active:bg-surface-2"
      )}
      accessibilityRole="radio"
      accessibilityLabel={displayName}
      accessibilityValue={runtime ? { text: runtime } : undefined}
      accessibilityState={{ checked: selected, disabled }}
      disabled={disabled}
      onPress={onPress}
    >
      <AgentFace agent={{ name, appearance }} size={36} />
      <View className="flex-1">
        <Text variant="item" numberOfLines={1}>
          {displayName}
        </Text>
        {runtime && (
          <View className="flex-row items-center gap-1.5">
            <ProviderMark provider={provider} size={14} />
            <Text variant="meta" tone="muted" numberOfLines={1} className="shrink">
              {runtime}
            </Text>
          </View>
        )}
      </View>
      {selected && <Icon icon={Check} size={18} />}
    </Pressable>
  );
}

export function AgentOptionsSkeleton() {
  const locale = useLocale();
  return (
    <View
      className="px-2.5"
      accessible
      accessibilityLabel={m.mobile_new_session_agent_loading({}, { locale })}
      accessibilityState={{ busy: true }}
    >
      {["w-28", "w-36", "w-24"].map(width => (
        <View key={width} className="min-h-14 flex-row items-center gap-3.25 px-2.5 py-2">
          <Skeleton className="size-9 rounded-pill" />
          <View className="flex-1 gap-1.5">
            <Skeleton className={cn("h-4", width)} />
            <Skeleton className="h-3.5 w-40" />
          </View>
        </View>
      ))}
    </View>
  );
}
