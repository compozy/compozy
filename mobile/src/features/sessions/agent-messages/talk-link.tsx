import { talkOfTurn } from "@compozy/client-core/transcript";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import MessagesSquare from "lucide-react-native/icons/messages-square";
import { useMemo, useSyncExternalStore } from "react";
import { Pressable } from "react-native";

import { Icon, Text } from "@/components/ui";

import type { SessionStore } from "../session-store";
import { agentMessagesOf } from "../transcript/agent-messages";
import type { TalkTarget } from "./talk-target";

export interface TalkLinkProps {
  store: SessionStore;
  /** The turn that asks the user. */
  turnId: string;
  onOpen(target: TalkTarget): void;
}

/**
 * "See the talk", next to a request. It shows only when a message of another agent started the turn,
 * because the mark of that message does not say what the agents agreed.
 */
export function TalkLink({ store, turnId, onOpen }: TalkLinkProps) {
  const locale = useLocale();
  const { entries, atStart } = useSyncExternalStore(store.subscribe, store.getSnapshot);
  const itemKey = useMemo(() => {
    const messages = entries.map(({ message }) => message);
    const { index, sources } = agentMessagesOf(messages, { atStart, running: true });
    return talkOfTurn(index, sources, turnId)?.key ?? null;
  }, [entries, atStart, turnId]);
  if (!itemKey) return null;
  return (
    <Pressable
      className="min-h-11 flex-row items-center gap-1.5 self-start px-2 active:opacity-60"
      accessibilityRole="button"
      onPress={() => onOpen({ itemKey, ring: true })}
    >
      <Icon icon={MessagesSquare} size={14} color="muted-foreground" />
      <Text variant="meta" weight="medium" tone="secondary">
        {m.transcript_messages_agent_see_the_talk({}, { locale })}
      </Text>
    </Pressable>
  );
}
