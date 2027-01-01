import {
  agentMessageDeliveryKinds,
  agentMessageShownOutcome,
  type AgentMessageContent,
  type AgentMessageDeliveryKind,
  type AgentMessageItem,
} from "@compozy/client-core/transcript";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import CornerDownRight from "lucide-react-native/icons/corner-down-right";
import Pause from "lucide-react-native/icons/pause";
import Reply from "lucide-react-native/icons/reply";
import Scissors from "lucide-react-native/icons/scissors";
import { ActivityIndicator, View } from "react-native";

import { Icon, Text, type IconComponent } from "@/components/ui";
import { cn } from "@/lib/cn";
import { useThemeColor } from "@/theme/use-theme-color";

import { deliveryText, outcomeText } from "./message-words";

const DELIVERY_GLYPH: Record<AgentMessageDeliveryKind, IconComponent> = {
  interim: Reply,
  held: Pause,
  steered: CornerDownRight,
  interrupted: Scissors,
  superseded: CornerDownRight,
};

interface MessageFactsProps {
  item: AgentMessageItem;
  content: AgentMessageContent;
}

/** The send in progress, the send that failed, or the end of a turn that gave no usual reply. */
function SendState({ item, content }: MessageFactsProps) {
  const locale = useLocale();
  const spinner = useThemeColor("muted-foreground");
  const outcome = agentMessageShownOutcome(item, content);
  if (item.send === "sending") {
    return (
      <View className="flex-row items-center gap-1.5">
        <ActivityIndicator size="small" color={spinner} />
        <Text variant="caption" tone="subtle">
          {m.transcript_messages_sending({}, { locale })}
        </Text>
      </View>
    );
  }
  const failed = item.send === "failed" || outcome === "failed";
  const text =
    item.send === "failed"
      ? m.transcript_messages_agent_could_not_send({}, { locale })
      : outcome && outcomeText(outcome, locale);
  if (!text) return null;
  return (
    <View className="flex-row items-center gap-1.5">
      <View className={cn("size-1.5 rounded-pill", failed ? "bg-destructive" : "bg-subtle")} />
      <Text variant="caption" tone={failed ? "destructive" : "subtle"}>
        {text}
      </Text>
    </View>
  );
}

/** How a message left and how it arrived. A usual message shows nothing. */
export function MessageStatus({ item, content, held }: MessageFactsProps & { held: boolean }) {
  const locale = useLocale();
  const kinds = agentMessageDeliveryKinds(item, content, held);
  const hasState = item.send === "sending" || item.send === "failed";
  if (!hasState && kinds.length === 0 && !agentMessageShownOutcome(item, content)) return null;
  return (
    <View className="flex-row flex-wrap items-center gap-x-2.5 gap-y-1">
      <SendState item={item} content={content} />
      {kinds.map(kind => (
        <View key={kind} className="flex-row items-center gap-1">
          <Icon icon={DELIVERY_GLYPH[kind]} size={12} color="subtle" />
          <Text variant="caption" tone="muted">
            {deliveryText(kind, locale)}
          </Text>
        </View>
      ))}
    </View>
  );
}
