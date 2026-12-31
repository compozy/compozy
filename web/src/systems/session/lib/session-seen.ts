import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { isSingular } from "@/lib/plural";
import type { SessionPayload } from "../types";

export function canMarkSeen(row: {
  attention_dismissible?: boolean;
  attention_acknowledgeable?: boolean;
}) {
  return row.attention_dismissible === true || row.attention_acknowledgeable === true;
}

/**
 * Whether a session below this one has something to see. A family that is all seen offers no verb,
 * and the daemon marks no family below an archived session.
 * `unseen` leaves out the provider's own subagents, because no mark can clear them.
 */
export function familyNeedsYou(session: SessionPayload) {
  if (session.archived_at) return false;
  return Boolean(
    session.children?.needs_you || session.annotated?.needs_you || session.subagent_summary?.unseen
  );
}

/** Undefined at zero: nothing waits, so there is nothing to say. */
export function pendingAnswerCount(count: number, locale: Locale) {
  if (count === 0) return undefined;
  const value = { count: count.toLocaleString(locale) };
  return isSingular(count, locale)
    ? m.session_list_still_pending_one(value, { locale })
    : m.session_list_still_pending_other(value, { locale });
}
