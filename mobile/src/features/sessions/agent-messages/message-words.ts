import type {
  AgentMessageContent,
  AgentMessageDeliveryKind,
  AgentMessageItem,
  AgentMessageMarkSummary,
  AgentMessageVerb,
  SessionReplyOutcome,
} from "@compozy/client-core/transcript";
import { agentMessageReplyOutcome } from "@compozy/client-core/transcript";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";

import { pluralForm } from "@/lib/plural";

import { countText, formatCount, type CountMessages, type Message } from "../transcript/messages";

// The words of the messages between agents. They are the words of the desktop.

const MESSAGES: CountMessages = {
  one: m.transcript_messages_agent_count_one,
  other: m.transcript_messages_agent_count_other,
};
const NOT_SENT: CountMessages = {
  one: m.transcript_messages_agent_not_sent_one,
  other: m.transcript_messages_agent_not_sent_other,
};
const MORE_SESSIONS: CountMessages = {
  one: m.transcript_messages_agent_more_sessions_one,
  other: m.transcript_messages_agent_more_sessions_other,
};

/** "3 messages", or "+2 · 14 messages" when the mark has more sessions than faces. */
export function markCountText(
  { total, overflowCount }: Pick<AgentMessageMarkSummary, "total" | "overflowCount">,
  locale: Locale
): string {
  if (overflowCount === 0) return countText(MESSAGES, total, locale);
  const text =
    pluralForm(total, locale) === "one"
      ? m.transcript_messages_agent_more_count_one
      : m.transcript_messages_agent_more_count_other;
  return text(
    { more: formatCount(overflowCount, locale), count: formatCount(total, locale) },
    { locale }
  );
}

/** "1 not sent". Null when every message left. */
export const markNotSentText = (failed: number, locale: Locale): string | null =>
  failed > 0 ? countText(NOT_SENT, failed, locale) : null;

/** "Partner replay, 3 messages". */
export function markFaceLabel(title: string, count: number, locale: Locale): string {
  const label =
    pluralForm(count, locale) === "one"
      ? m.transcript_messages_agent_face_one
      : m.transcript_messages_agent_face_other;
  return label({ title, count: formatCount(count, locale) }, { locale });
}

/** The spoken name of a mark: its sessions, its messages, and the ones that did not leave. */
export function markLabel(
  names: readonly string[],
  { total, overflowCount, failedCount }: AgentMessageMarkSummary,
  locale: Locale
): string {
  const peers = [
    ...names,
    ...(overflowCount > 0 ? [countText(MORE_SESSIONS, overflowCount, locale)] : []),
  ].join(", ");
  const label =
    pluralForm(total, locale) === "one"
      ? m.transcript_messages_agent_mark_label_one
      : m.transcript_messages_agent_mark_label_other;
  const summary = label({ peers, count: formatCount(total, locale) }, { locale });
  const notSent = markNotSentText(failedCount, locale);
  return notSent
    ? m.transcript_messages_agent_mark_label_not_sent({ summary, notSent }, { locale })
    : summary;
}

const VERBS: Record<AgentMessageVerb, Message> = {
  asks: m.transcript_messages_agent_asks,
  answers: m.transcript_messages_agent_answers,
  tells: m.transcript_messages_agent_tells,
};

export const verbText = (verb: AgentMessageVerb, locale: Locale): string =>
  VERBS[verb]({}, { locale });

const OUTCOMES: Record<SessionReplyOutcome, Message> = {
  completed: m.transcript_messages_completed,
  failed: m.transcript_messages_failed,
  canceled: m.transcript_messages_canceled,
  dropped: m.transcript_messages_dropped,
  expired: m.transcript_messages_no_reply,
  unknown: m.transcript_messages_unknown,
};

export const outcomeText = (outcome: SessionReplyOutcome, locale: Locale): string =>
  OUTCOMES[outcome]({}, { locale });

const DELIVERIES: Record<AgentMessageDeliveryKind, Message> = {
  interim: m.transcript_messages_interim_reply,
  held: m.transcript_messages_held_until_it_resumes,
  steered: m.transcript_messages_steered,
  interrupted: m.transcript_messages_interrupted,
  superseded: m.transcript_messages_superseded,
};

export const deliveryText = (kind: AgentMessageDeliveryKind, locale: Locale): string =>
  DELIVERIES[kind]({}, { locale });

/** What CompozyOS says for a reply that has no text of the agent. */
const FIXED_REPLIES: Partial<Record<SessionReplyOutcome, Message>> = {
  dropped: m.transcript_messages_the_message_was_removed_from_the_queue_before,
  expired: m.transcript_messages_no_reply_arrived_in_time_the_message_may,
  unknown: m.transcript_messages_the_message_may_not_have_been_delivered_check,
};

export interface MessageBody {
  text: string;
  /** `fixed` is a sentence of CompozyOS, and `failed` is the error of a turn. */
  kind: "markdown" | "fixed" | "failed";
}

/** The body of a message with the sentence that replaces a missing reply. */
export function messageBody(
  item: AgentMessageItem,
  content: AgentMessageContent,
  locale: Locale
): MessageBody {
  const { text } = content;
  if (item.source !== "reply") return { kind: "markdown", text };
  const outcome = agentMessageReplyOutcome(item, content);
  const fixed = FIXED_REPLIES[outcome]?.({}, { locale });
  if (fixed) {
    return { kind: "fixed", text: outcome === "unknown" ? text.trim() || fixed : fixed };
  }
  if (text.trim() === "") {
    return { kind: "fixed", text: m.transcript_messages_no_reply_text({}, { locale }) };
  }
  return { kind: outcome === "failed" ? "failed" : "markdown", text };
}
