import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import CornerDownRight from "lucide-react-native/icons/corner-down-right";
import FileText from "lucide-react-native/icons/file-text";
import MessageCircleQuestion from "lucide-react-native/icons/message-circle-question";
import MessagesSquare from "lucide-react-native/icons/messages-square";
import Send from "lucide-react-native/icons/send";
import Zap from "lucide-react-native/icons/zap";
import type { ReactNode } from "react";
import { Pressable, View } from "react-native";
import Animated from "react-native-reanimated";

import { Icon, Markdown, markdownText, Text, type IconComponent } from "@/components/ui";
import type { SessionRef } from "@/data/sessions";

import { Disclosure, Spinner } from "./activity-line";
import { countText, type CountMessages } from "./messages";
import { DETAIL_ENTER } from "./tool-call-row";
import { TranscriptFace } from "./transcript-face";
import type { AnswerRow, ReportRow, SessionMessageRow } from "./transcript-rows";

const CARD = "rounded-lg border border-line bg-card px-3.5 py-3";

const DIRECTION_GLYPH: Record<SessionMessageRow["direction"], IconComponent> = {
  received: MessagesSquare,
  sent: Send,
  reply: CornerDownRight,
  automated: Zap,
};

/** The closed card shows the start of the message. */
const PREVIEW_LINES = 3;
/** More text than the preview lines can hold, so a long message is not read in full. */
const PREVIEW_LENGTH = 600;

const EARLIER_MESSAGES: CountMessages = {
  one: m.mobile_transcript_earlier_messages_one,
  other: m.mobile_transcript_earlier_messages_other,
};

function MessageMark({ row, session }: { row: SessionMessageRow; session: SessionRef | null }) {
  if (row.busy) return <Spinner />;
  if (row.agentName)
    return <TranscriptFace session={session} agentName={row.agentName} size={18} />;
  return (
    <Icon
      icon={DIRECTION_GLYPH[row.direction]}
      size={15}
      color={row.failed ? "destructive" : "muted-foreground"}
    />
  );
}

export interface SessionMessageCardProps {
  row: SessionMessageRow;
  session: SessionRef | null;
  open: boolean;
  onToggle(): void;
}

/** A message between this session and another one. It is not from the user, and the card says so. */
export function SessionMessageCard({ row, session, open, onToggle }: SessionMessageCardProps) {
  const locale = useLocale();
  const preview = markdownText(row.text.slice(0, PREVIEW_LENGTH));
  const facts = [
    ...row.facts,
    row.earlier.length > 0 && countText(EARLIER_MESSAGES, row.earlier.length, locale),
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <View className={CARD}>
      <Pressable
        className="gap-1.5 active:opacity-60"
        accessibilityRole="button"
        accessibilityLabel={[row.title, facts, preview.slice(0, 200)].filter(Boolean).join(". ")}
        accessibilityState={{ expanded: open }}
        onPress={onToggle}
      >
        <View className="min-h-6 flex-row items-center gap-2.25">
          <MessageMark row={row} session={session} />
          <Text
            variant="meta"
            weight="medium"
            tone={row.failed ? "destructive" : "default"}
            numberOfLines={1}
            className="flex-1"
          >
            {row.title}
          </Text>
          <Disclosure open={open} />
        </View>
        {facts !== "" && (
          <Text variant="caption" tone="muted">
            {facts}
          </Text>
        )}
        {!open && preview !== "" && (
          <Text variant="meta" tone="muted" numberOfLines={PREVIEW_LINES}>
            {preview}
          </Text>
        )}
      </Pressable>
      {open && (
        <Animated.View entering={DETAIL_ENTER} className="gap-3 pt-2">
          {row.earlier.map((text, index) => (
            <View
              // Earlier messages only grow at the end.
              key={index}
              className="border-b border-line-soft pb-3 opacity-75"
            >
              <Markdown>{text}</Markdown>
            </View>
          ))}
          {row.text !== "" && <Markdown>{row.text}</Markdown>}
        </Animated.View>
      )}
    </View>
  );
}

function CardHead({ icon, children }: { icon: IconComponent; children: ReactNode }) {
  return (
    <View className="flex-row items-center gap-2.25">
      <Icon icon={icon} size={15} color="muted-foreground" />
      <Text variant="meta" weight="medium" accessibilityRole="header" className="flex-1">
        {children}
      </Text>
    </View>
  );
}

/** The questions of the agent with the answers that the user gave. */
export function AnswersCard({ row }: { row: AnswerRow }) {
  const locale = useLocale();
  const title =
    row.items.length === 1
      ? m.mobile_transcript_your_answers_one({}, { locale })
      : m.mobile_transcript_your_answers_other({}, { locale });
  return (
    <View className={`${CARD} gap-2.5`}>
      <CardHead icon={MessageCircleQuestion}>{title}</CardHead>
      {row.items.map(item => (
        <View key={item.id} className="gap-0.5" accessible>
          <Text variant="caption" tone="muted">
            {item.question}
          </Text>
          <Text variant="meta" tone={item.answer ? "default" : "subtle"}>
            {item.answer ?? m.mobile_transcript_no_answer({}, { locale })}
          </Text>
        </View>
      ))}
    </View>
  );
}

/** A report of an always-on agent. Its choices stay on the computer. */
export function ReportCard({ row }: { row: ReportRow }) {
  return (
    <View className={`${CARD} gap-2.5`}>
      <CardHead icon={FileText}>{row.title}</CardHead>
      {row.text !== "" && <Markdown>{row.text}</Markdown>}
      {row.proposals.map((proposal, index) => (
        <View
          // The proposals of a sent report never change.
          key={index}
          className="gap-0.5 border-t border-line-soft pt-2.5"
        >
          <Text variant="meta" weight="medium">
            {proposal.title}
          </Text>
          {proposal.text !== "" && (
            <Text variant="caption" tone="muted">
              {proposal.text}
            </Text>
          )}
        </View>
      ))}
    </View>
  );
}
