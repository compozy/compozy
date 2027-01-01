import * as m from "@compozy/i18n/messages/mobile_session";
import * as t from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import CloudOff from "lucide-react-native/icons/cloud-off";
import MessagesSquare from "lucide-react-native/icons/messages-square";
import { View } from "react-native";

import { Button, EmptyState, Skeleton } from "@/components/ui";

import { AgentConversation, type AgentConversationProps } from "./agent-conversation";

export interface SessionMessagesProps extends AgentConversationProps {
  status: "loading" | "unreachable" | "ready";
  onRetry(): void;
}

/** The screen of the messages between agents. The session below it has their marks. */
export function SessionMessages({ status, onRetry, ...conversation }: SessionMessagesProps) {
  const locale = useLocale();
  const { talk, older } = conversation;
  if (status === "loading") return <ConversationSkeleton />;
  if (status === "unreachable") {
    return (
      <EmptyState
        className="flex-1 bg-background"
        icon={CloudOff}
        title={m.mobile_session_unreachable_title({}, { locale })}
        actions={
          <Button
            label={m.mobile_session_try_again({}, { locale })}
            variant="secondary"
            onPress={onRetry}
          />
        }
      />
    );
  }
  if (talk.index.itemByKey.size === 0) {
    return (
      <EmptyState
        className="flex-1 bg-background"
        icon={MessagesSquare}
        title={m.mobile_session_no_agent_messages({}, { locale })}
        actions={
          older.available && (
            <Button
              label={t.transcript_load_older_messages({}, { locale })}
              variant="secondary"
              loading={older.loading}
              onPress={older.onLoad}
            />
          )
        }
      />
    );
  }
  return <AgentConversation {...conversation} />;
}

function ConversationSkeleton() {
  const locale = useLocale();
  return (
    <View
      className="flex-1 gap-5 bg-background px-3 pt-6"
      accessible
      accessibilityLabel={m.mobile_session_loading({}, { locale })}
      accessibilityState={{ busy: true }}
    >
      <Skeleton className="ml-9 h-16 w-3/4 rounded-xl" />
      <View className="items-end pr-9">
        <Skeleton className="h-11 w-3/5 rounded-xl" />
      </View>
      <Skeleton className="ml-9 h-24 w-3/4 rounded-xl" />
    </View>
  );
}
