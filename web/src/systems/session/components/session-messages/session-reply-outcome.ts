import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";
import type { SessionReplyOutcome } from "@/systems/session/lib/session-message-payload";

/** The outcome word on the reply card (S2); the sent card says "Replied" for completed (S3). */
export const SESSION_REPLY_OUTCOME_WORD = (
  locale: Locale
): Record<SessionReplyOutcome, string> => ({
  get completed() {
    return m.transcript_messages_completed({}, { locale });
  },
  get failed() {
    return m.transcript_messages_failed({}, { locale });
  },
  get canceled() {
    return m.transcript_messages_canceled({}, { locale });
  },
  get dropped() {
    return m.transcript_messages_dropped({}, { locale });
  },
  get expired() {
    return m.transcript_messages_no_reply({}, { locale });
  },
  get unknown() {
    return m.transcript_messages_unknown({}, { locale });
  },
});

const FIXED_REPLY_BODY = (locale: Locale): Partial<Record<SessionReplyOutcome, string>> => ({
  get dropped() {
    return m.transcript_messages_the_message_was_removed_from_the_queue_before({}, { locale });
  },
  get expired() {
    return m.transcript_messages_no_reply_arrived_in_time_the_message_may({}, { locale });
  },
  get unknown() {
    return m.transcript_messages_the_message_may_not_have_been_delivered_check({}, { locale });
  },
});

export type SessionReplyBody = { kind: "fixed"; text: string } | { kind: "answer"; text: string };

/** Shared reply-body decision used by both `SessionReplyCard` and the messages drawer. */
export function resolveSessionReplyBody(
  outcome: SessionReplyOutcome,
  text: string,
  locale: Locale
): SessionReplyBody {
  const fixed = FIXED_REPLY_BODY(locale)[outcome];
  if (fixed) return { kind: "fixed", text: outcome === "unknown" ? text.trim() || fixed : fixed };
  if (text.trim() === "") {
    return { kind: "fixed", text: m.transcript_messages_no_reply_text({}, { locale }) };
  }
  return { kind: "answer", text };
}
