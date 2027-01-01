import type { AgentMessageItem, AgentMessagePeer } from "@compozy/client-core/transcript";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { View } from "react-native";

import { Text } from "@/components/ui";
import type { SessionRef } from "@/data/sessions";
import { cn } from "@/lib/cn";

import { formatClock } from "../transcript/clock";
import { verbText } from "./message-words";
import { useAgentPeer, type AgentPeer } from "./use-agent-peer";

/** This session, as the writer of its own messages. */
export interface ConversationSelf {
  session: SessionRef;
  agentName: string;
  /** What the user reads. */
  label: string;
  ink: string | null;
}

export type OpenPeer = (ref: SessionRef, title: string) => void;

interface PeerNameProps {
  peer: Pick<AgentPeer, "name" | "ink" | "ref">;
  writer?: boolean;
  onOpen?: OpenPeer;
}

/** The name of the other session. A press opens that session. */
function PeerName({ peer: { name, ink, ref }, writer = false, onOpen }: PeerNameProps) {
  const locale = useLocale();
  const open = ref && onOpen ? () => onOpen(ref, name) : undefined;
  return (
    <Text
      variant="meta"
      weight="medium"
      tone="secondary"
      numberOfLines={1}
      className="shrink"
      style={writer && ink ? { color: ink } : undefined}
      accessibilityRole={open ? "link" : undefined}
      accessibilityLabel={
        open ? m.transcript_messages_open_title({ title: name }, { locale }) : undefined
      }
      onPress={open}
      hitSlop={10}
    >
      {name}
    </Text>
  );
}

function ExtraPeer({
  peer,
  session,
  onOpen,
}: {
  peer: AgentMessagePeer;
  session: SessionRef;
  onOpen?: OpenPeer;
}) {
  return (
    <>
      <Text variant="meta" tone="subtle">
        ,
      </Text>
      <PeerName peer={useAgentPeer(peer, session)} onOpen={onOpen} />
    </>
  );
}

export interface MessageHeaderProps {
  item: AgentMessageItem;
  at: number | null;
  self: ConversationSelf;
  /** The first session of the message. */
  peer: AgentPeer | null;
  onOpen?: OpenPeer;
}

/** "Maestro asks Partner replay 14:02": the writer, what the message is, and its reader. */
export function MessageHeader({ item, at, self, peer, onOpen }: MessageHeaderProps) {
  const locale = useLocale();
  const outgoing = item.direction === "out";
  const own = (
    <Text
      variant="meta"
      weight="medium"
      tone="secondary"
      numberOfLines={1}
      className="shrink"
      style={outgoing && self.ink ? { color: self.ink } : undefined}
    >
      {self.label}
    </Text>
  );
  const other = peer && <PeerName peer={peer} writer={!outgoing} onOpen={onOpen} />;
  return (
    <View className={cn("min-h-6 flex-row items-baseline gap-1", outgoing && "justify-end")}>
      {outgoing ? own : other}
      <Text variant="meta" tone="subtle">
        {verbText(item.verb, locale)}
      </Text>
      {outgoing ? other : own}
      {item.direction === "out" &&
        item.peers
          .slice(1)
          .map(extra => (
            <ExtraPeer
              key={`${extra.computerId ?? extra.computerName ?? ""}:${extra.sessionId}`}
              peer={extra}
              session={self.session}
              onOpen={onOpen}
            />
          ))}
      {at !== null && (
        <Text variant="caption" tone="subtle" tabular className="pl-0.5">
          {formatClock(at)}
        </Text>
      )}
    </View>
  );
}
