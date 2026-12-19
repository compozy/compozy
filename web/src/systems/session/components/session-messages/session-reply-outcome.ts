import * as m from "@compozy/i18n/messages/transcript_messages";
import type { SessionReplyOutcome } from "@/systems/session/lib/session-message-payload";

/** The outcome word on the reply card (S2); the sent card says "Replied" for completed (S3). */
export const SESSION_REPLY_OUTCOME_WORD: Record<SessionReplyOutcome, string> = {
  get completed() {
    return m.transcript_messages_completed();
  },
  get failed() {
    return m.transcript_messages_failed();
  },
  get canceled() {
    return m.transcript_messages_canceled();
  },
  get dropped() {
    return m.transcript_messages_dropped();
  },
  get expired() {
    return m.transcript_messages_no_reply();
  },
  get unknown() {
    return m.transcript_messages_unknown();
  },
};
