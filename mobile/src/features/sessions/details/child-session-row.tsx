import * as m from "@compozy/i18n/messages/mobile_details";
import { useLocale } from "@compozy/i18n/react";
import { Pressable, View } from "react-native";

import { ProviderMark, StateGlyph, Text } from "@/components/ui";
import { SessionAgentFace } from "@/features/agents/session-agent-face";

import { faceState } from "../list/session-row-model";
import type { ChildSession } from "./session-details-model";

/** One session that the open one started: its state and title, then its agent and model. */
export function ChildSessionRow({ child, onPress }: { child: ChildSession; onPress(): void }) {
  const locale = useLocale();
  const { ref, title, agentName, provider, signal, detail, time } = child;
  const failed = signal.glyph === "failed";
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={[title, signal.label, agentName, detail, time]
        .filter((part, index, parts) => parts.indexOf(part) === index)
        .join(", ")}
      accessibilityHint={m.mobile_details_opens_session({}, { locale })}
      onPress={onPress}
      className="min-h-11 flex-row items-start gap-2.5 px-4 py-2.5 active:bg-surface-2"
    >
      <View className="pt-1.25">
        <StateGlyph state={signal.glyph} size={14} />
      </View>
      <View className="min-w-0 flex-1 gap-1">
        <View className="flex-row items-baseline gap-2">
          <Text variant="item" numberOfLines={1} className="min-w-0 flex-1">
            {title}
          </Text>
          <Text variant="caption" tone="muted" tabular className="shrink-0">
            {time}
          </Text>
        </View>
        <View className="flex-row items-center gap-1.5">
          <SessionAgentFace
            computerId={ref.computerId}
            workspaceId={ref.workspaceId}
            agentName={agentName}
            size={19}
            state={faceState(signal.glyph)}
            decorative
          />
          <ProviderMark provider={provider} size={15} />
          <Text
            variant="caption"
            tone={failed ? "destructive" : signal.needsYou ? "attn" : "muted"}
            weight={failed || signal.needsYou ? "medium" : "normal"}
            numberOfLines={1}
            className="min-w-0 shrink"
          >
            {detail}
          </Text>
        </View>
      </View>
    </Pressable>
  );
}
