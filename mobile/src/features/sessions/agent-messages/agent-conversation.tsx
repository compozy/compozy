import type { AgentMessageDrawerRow, AgentMessageMark } from "@compozy/client-core/transcript";
import {
  agentMessageSectionSpan,
  resolveActiveItemKey,
  resolveMarkNavigation,
} from "@compozy/client-core/transcript";
import type { Locale } from "@compozy/i18n";
import * as t from "@compozy/i18n/messages/transcript";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { LegendList, type LegendListRef } from "@legendapp/list/react-native";
import ChevronDown from "lucide-react-native/icons/chevron-down";
import ChevronUp from "lucide-react-native/icons/chevron-up";
import { memo, useMemo, useRef, useState } from "react";
import { View } from "react-native";
import { useReducedMotion } from "react-native-reanimated";

import { Button, IconButton, Text } from "@/components/ui";
import type { TranscriptMessage } from "@/data/sessions";
import { useStableHandler } from "@/lib/use-stable-handler";
import { useThemeColor } from "@/theme/use-theme-color";

import { isEqual } from "../share-equal";
import type { AgentMessages } from "../transcript/agent-messages";
import type { LoadAttachment } from "../transcript/attachment-thumbnail";
import { formatClock } from "../transcript/clock";
import { AgentMessageBubble } from "./agent-message-bubble";
import { conversationOf, type ConversationRow } from "./conversation-rows";
import type { ConversationSelf, OpenPeer } from "./message-header";
import type { TalkTarget } from "./talk-target";

export interface OlderMessages {
  available: boolean;
  loading: boolean;
  /** The last read got no answer. */
  failed: boolean;
  onLoad(): void;
}

export interface AgentConversationProps {
  /** The messages between agents of the loaded transcript. */
  talk: AgentMessages;
  messages: readonly TranscriptMessage[];
  self: ConversationSelf;
  /** Where the conversation opens. */
  target: TalkTarget;
  older: OlderMessages;
  loadAttachment: LoadAttachment;
  onOpenPeer?: OpenPeer;
}

const CONTENT = { paddingHorizontal: 12, paddingBottom: 24 } as const;
const FOLLOW_END = {
  animated: false,
  on: { dataChange: true, itemLayout: true },
} as const;
const VIEWABILITY = { itemVisiblePercentThreshold: 20 } as const;

interface RowProps extends Pick<AgentConversationProps, "self" | "loadAttachment" | "onOpenPeer"> {
  row: ConversationRow;
  ring: boolean;
  older: OlderMessages;
  onTarget(target: TalkTarget): void;
}

const Row = memo(function Row({ row, self, older, ...props }: RowProps) {
  if (row.kind === "older") return <OlderRow {...older} />;
  if (row.kind === "moment") return <Moment row={row} self={self} />;
  return <AgentMessageBubble row={row} self={self} {...props} />;
}, isEqual);

function OlderRow({ loading, failed, onLoad }: OlderMessages) {
  const locale = useLocale();
  return (
    <View className="items-center gap-2 py-3">
      {failed && (
        <Text variant="meta" tone="destructive" accessibilityLiveRegion="polite">
          {m.transcript_messages_agent_could_not_load_older({}, { locale })}
        </Text>
      )}
      <Button
        label={
          failed
            ? t.transcript_try_again({}, { locale })
            : t.transcript_load_older_messages({}, { locale })
        }
        variant="secondary"
        loading={loading}
        onPress={onLoad}
      />
    </View>
  );
}

/** One line of the main conversation: who wrote it, its start, and its time. */
function Moment({
  row,
  self,
}: {
  row: Extract<ConversationRow, { kind: "moment" }>;
  self: ConversationSelf;
}) {
  const locale = useLocale();
  const writer =
    row.writer === "operator" ? m.transcript_messages_agent_you({}, { locale }) : self.label;
  return (
    <View className="mt-4 flex-row items-baseline gap-2 border-b border-line-soft pb-2" accessible>
      <Text variant="meta" weight="medium" tone="secondary" numberOfLines={1}>
        {writer}
      </Text>
      <Text variant="meta" tone="muted" numberOfLines={1} className="flex-1">
        {row.text}
      </Text>
      {row.at !== null && (
        <Text variant="caption" tone="subtle" tabular>
          {formatClock(row.at)}
        </Text>
      )}
    </View>
  );
}

function timeRange(
  { index }: AgentMessages,
  itemKey: string | null,
  locale: Locale
): string | null {
  const span = agentMessageSectionSpan(index, itemKey);
  if (!span) return null;
  const from = formatClock(span.fromMs);
  const to = formatClock(span.toMs);
  return from === to ? from : m.transcript_messages_agent_time_range({ from, to }, { locale });
}

/** The time of the messages in view, and the way to the marks around them. */
function MarkBar({
  range,
  previous,
  next,
  onGo,
}: {
  range: string | null;
  previous: AgentMessageMark | null;
  next: AgentMessageMark | null;
  onGo(mark: AgentMessageMark | null): void;
}) {
  const locale = useLocale();
  return (
    <View className="flex-row items-center border-b border-line-soft pl-4 pr-1.5">
      <Text variant="meta" tone="muted" tabular className="flex-1">
        {range}
      </Text>
      <IconButton
        icon={ChevronUp}
        label={m.transcript_messages_agent_previous_mark({}, { locale })}
        disabled={!previous}
        onPress={() => onGo(previous)}
      />
      <IconButton
        icon={ChevronDown}
        label={m.transcript_messages_agent_next_mark({}, { locale })}
        disabled={!next}
        onPress={() => onGo(next)}
      />
    </View>
  );
}

/**
 * The messages between agents of one session, in time order. It opens at the message that the user
 * pressed, and follows new messages only while the reader is at the end.
 */
export function AgentConversation({
  talk,
  messages,
  self,
  target: opening,
  older,
  loadAttachment,
  onOpenPeer,
}: AgentConversationProps) {
  const locale = useLocale();
  const background = useThemeColor("background");
  const reducedMotion = useReducedMotion();
  const list = useRef<LegendListRef>(null);
  /** The message that the reader went to from here. */
  const [chosen, setChosen] = useState<TalkTarget | null>(null);
  const target = chosen ?? opening;
  /** The first message in view after the reader moved the list. */
  const [visibleKey, setVisibleKey] = useState<string | null>(null);
  const moved = useRef(false);

  const conversation = useMemo(
    () => conversationOf(talk, messages, older.available),
    [talk, messages, older.available]
  );
  const { rows } = conversation;
  const [start] = useState(() => rows.findIndex(({ key }) => key === opening.itemKey));

  // The rows change with each token, and a new function draws every row in view again.
  const goTo = useStableHandler((next: TalkTarget) => {
    const index = rows.findIndex(({ key }) => key === next.itemKey);
    if (index < 0) return;
    moved.current = false;
    setVisibleKey(null);
    setChosen(next);
    void list.current?.scrollToIndex({ index, animated: !reducedMotion });
  });

  const active = resolveActiveItemKey(talk.index, target.itemKey, visibleKey);
  const { previousMark, nextMark } = resolveMarkNavigation(talk.index, active);

  const renderItem = ({ item }: { item: AgentMessageDrawerRow }) => (
    <Row
      row={conversation.read(item, locale)}
      ring={target.ring && target.itemKey === item.key}
      self={self}
      older={older}
      loadAttachment={loadAttachment}
      onTarget={goTo}
      onOpenPeer={onOpenPeer}
    />
  );

  return (
    <View className="flex-1 bg-background">
      <MarkBar
        range={timeRange(talk, active, locale)}
        previous={previousMark}
        next={nextMark}
        onGo={mark => {
          const itemKey = mark?.itemKeys[0];
          if (itemKey) goTo({ itemKey, ring: false });
        }}
      />
      <LegendList
        ref={list}
        style={{ flex: 1, backgroundColor: background }}
        contentContainerStyle={CONTENT}
        data={rows}
        // The same rows can have new text, and a press moves the ring.
        extraData={renderItem}
        keyExtractor={row => row.key}
        getItemType={row => row.kind}
        estimatedItemSize={110}
        {...(start < 0 ? { initialScrollAtEnd: true } : { initialScrollIndex: start })}
        maintainScrollAtEnd={FOLLOW_END}
        maintainVisibleContentPosition
        viewabilityConfig={VIEWABILITY}
        onScrollBeginDrag={() => {
          moved.current = true;
        }}
        onViewableItemsChanged={({ viewableItems }) => {
          if (!moved.current) return;
          const first = viewableItems.find(({ item }) => item.kind === "item");
          if (first) setVisibleKey(first.key);
        }}
        renderItem={renderItem}
      />
    </View>
  );
}
