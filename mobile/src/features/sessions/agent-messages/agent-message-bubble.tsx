import type { AgentMessageContent, AgentMessageItem } from "@compozy/client-core/transcript";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import Scissors from "lucide-react-native/icons/scissors";
import { Pressable, View } from "react-native";

import { Icon, Markdown, Text } from "@/components/ui";
import { SessionAgentFace } from "@/features/agents/session-agent-face";
import { cn } from "@/lib/cn";

import { AttachmentThumbnail, type LoadAttachment } from "../transcript/attachment-thumbnail";
import { Clamped } from "../transcript/clamped";
import { FileTile } from "../transcript/user-message";
import type { ConversationQuote, ConversationRow } from "./conversation-rows";
import { MessageHeader, type ConversationSelf, type OpenPeer } from "./message-header";
import { MessageStatus } from "./message-status";
import { messageBody } from "./message-words";
import { PeerFace } from "./peer-face";
import type { TalkTarget } from "./talk-target";
import { useAgentPeer, type AgentPeer } from "./use-agent-peer";

const FACE = 28;
/** Text of this length, or with a line break, can hold a list or a table. They need the full width. */
const FULL_WIDTH_LENGTH = 48;

const NO_PEER = { sessionId: "", workspaceId: "", agentName: null, titleAtSend: null };

function FailedBody({ content }: { content: AgentMessageContent }) {
  const locale = useLocale();
  const error = content.error?.trim() ?? "";
  const text = content.text.trim() === error ? "" : content.text.trim();
  return (
    <View className="gap-1.5">
      {error !== "" && (
        <Text variant="body" tone="destructive" selectable>
          {error}
        </Text>
      )}
      {text !== "" && (
        <View className={cn("gap-1", error !== "" && "border-t border-line-soft pt-1.5")}>
          <Text variant="caption" tone="subtle">
            {m.transcript_messages_message_not_sent({}, { locale })}
          </Text>
          <Markdown className="opacity-75">{text}</Markdown>
        </View>
      )}
    </View>
  );
}

function Body({ item, content }: { item: AgentMessageItem; content: AgentMessageContent }) {
  const locale = useLocale();
  if (item.send === "failed") return <FailedBody content={content} />;
  const { text, kind } = messageBody(item, content, locale);
  if (kind === "markdown") {
    return (
      <Markdown className={content.delivery === "superseded" ? "opacity-60" : undefined}>
        {text}
      </Markdown>
    );
  }
  return (
    <Text variant="body" tone={kind === "failed" ? "destructive" : "muted"} selectable>
      {text}
    </Text>
  );
}

interface QuoteProps {
  quote: ConversationQuote;
  self: ConversationSelf;
  onTarget(target: TalkTarget): void;
}

/** The question that the message answers, or what the other side said before it. */
function Quote({ quote, self, onTarget }: QuoteProps) {
  const locale = useLocale();
  const { item, kind, text } = quote;
  const peer = useAgentPeer(item.peers[0] ?? NO_PEER, self.session);
  const name = item.direction === "in" ? peer.name : self.label;
  const question = kind === "question";
  const label = question
    ? m.transcript_messages_agent_go_to_question
    : m.transcript_messages_agent_go_to_context;
  return (
    <Pressable
      className={cn(
        "border-l-2 border-line-strong active:opacity-60",
        question ? "rounded-r-md bg-background/60 px-2.5 py-1.5" : "pl-2"
      )}
      hitSlop={question ? 4 : 12}
      accessibilityRole="button"
      accessibilityLabel={label({ name }, { locale })}
      onPress={() => onTarget({ itemKey: item.key, ring: true })}
    >
      <Text variant="meta" weight="medium" tone="secondary" numberOfLines={1}>
        {name}
        {!question && text !== "" && <Text variant="meta" tone="muted">{`  ${text}`}</Text>}
      </Text>
      {question && text !== "" && (
        <Text variant="meta" tone="muted" numberOfLines={2}>
          {text}
        </Text>
      )}
    </Pressable>
  );
}

/** A long reply is cut by the computer. The other session has all of it. */
function TruncatedNote({ peer, onOpen }: { peer: AgentPeer | null; onOpen?: OpenPeer }) {
  const locale = useLocale();
  const { ref, name } = peer ?? {};
  return (
    <View className="flex-row items-center gap-1.5 border-t border-line-soft pt-1.5">
      <Icon icon={Scissors} size={12} color="subtle" />
      <Text variant="caption" tone="subtle">
        {m.transcript_messages_reply_truncated({}, { locale })}
      </Text>
      {ref && name && onOpen && (
        <Text
          variant="caption"
          weight="medium"
          tone="secondary"
          accessibilityRole="link"
          onPress={() => onOpen(ref, name)}
          hitSlop={12}
        >
          {m.transcript_messages_read_the_full_turn({}, { locale })}
        </Text>
      )}
    </View>
  );
}

function isHeld(item: AgentMessageItem, peer: AgentPeer | null): boolean {
  if (!item.held || item.send === "failed" || !peer?.paused) return false;
  return item.wait === null || item.wait === "open";
}

/** The side that must still answer a recorded question. */
function waitsFor(
  item: AgentMessageItem,
  self: ConversationSelf,
  peer: AgentPeer | null
): string | null {
  if (item.wait !== "open" || item.send === "failed" || item.send === "sending") return null;
  return item.direction === "out" ? (peer?.name ?? null) : self.label;
}

export interface AgentMessageBubbleProps {
  row: Extract<ConversationRow, { kind: "message" }>;
  self: ConversationSelf;
  /** The reader asked for this message. */
  ring: boolean;
  loadAttachment: LoadAttachment;
  onTarget(target: TalkTarget): void;
  onOpenPeer?: OpenPeer;
}

/** One message between agents. This session writes on the right, and the other ones on the left. */
export function AgentMessageBubble({
  row,
  self,
  ring,
  loadAttachment,
  onTarget,
  onOpenPeer,
}: AgentMessageBubbleProps) {
  const locale = useLocale();
  const { item, content, attachments, quote, continues } = row;
  const first = item.peers[0];
  const view = useAgentPeer(first ?? NO_PEER, self.session);
  const peer = first ? view : null;
  const outgoing = item.direction === "out";
  const waiting = waitsFor(item, self, peer);
  const noReply = item.source === "received" ? peer?.noReply : null;
  const wide = content.text.length > FULL_WIDTH_LENGTH || content.text.includes("\n");
  const face = outgoing ? (
    <SessionAgentFace
      computerId={self.session.computerId}
      workspaceId={self.session.workspaceId}
      agentName={self.agentName}
      size={FACE}
      state="unknown"
      decorative
    />
  ) : (
    <PeerFace agent={peer?.agent ?? null} size={FACE} />
  );
  return (
    <View
      className={cn("gap-2", outgoing ? "flex-row-reverse pl-9" : "flex-row pr-9")}
      style={{ paddingTop: continues ? 4 : 18 }}
    >
      <View style={{ width: FACE }}>{!continues && face}</View>
      <View className={cn("min-w-0 flex-1 gap-1", outgoing ? "items-end" : "items-start")}>
        {!continues && (
          <MessageHeader
            item={item}
            at={content.timestampMs ?? item.timestampMs}
            self={self}
            peer={peer}
            onOpen={onOpenPeer}
          />
        )}
        <View
          className={cn(
            "max-w-full gap-1.5 rounded-xl border-2 border-transparent px-3 py-2",
            outgoing ? "bg-surface-2" : "bg-surface-2/50",
            wide && "self-stretch",
            ring && "border-line-focus"
          )}
        >
          {quote && <Quote quote={quote} self={self} onTarget={onTarget} />}
          <MessageStatus item={item} content={content} held={isHeld(item, peer)} />
          <Clamped>
            <Body item={item} content={content} />
          </Clamped>
          {attachments.map(attachment =>
            attachment.isImage ? (
              <AttachmentThumbnail
                key={attachment.id}
                attachment={attachment}
                load={loadAttachment}
              />
            ) : (
              <FileTile key={attachment.id} name={attachment.name} />
            )
          )}
          {noReply && (
            <Text variant="caption" tone="subtle">
              {noReply}
            </Text>
          )}
          {item.source === "reply" && content.truncated && (
            <TruncatedNote peer={peer} onOpen={onOpenPeer} />
          )}
        </View>
        {waiting && (
          <Text variant="caption" tone="subtle">
            {m.transcript_messages_agent_not_answered_yet({ name: waiting }, { locale })}
          </Text>
        )}
      </View>
    </View>
  );
}
