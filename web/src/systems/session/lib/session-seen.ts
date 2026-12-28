import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import type { SessionPayload } from "../types";

export function canMarkSeen(row: {
  attention_dismissible?: boolean;
  attention_acknowledgeable?: boolean;
}) {
  return row.attention_dismissible === true || row.attention_acknowledgeable === true;
}

export function hasSessionFamily(session: SessionPayload) {
  return Boolean(
    session.children?.total || session.subagent_summary?.total || session.annotated?.total
  );
}

export function pendingAnswerCount(count: number, locale: Locale) {
  const value = { count: new Intl.NumberFormat(locale).format(count) };
  return new Intl.PluralRules(locale).select(count) === "one"
    ? m.session_list_still_pending_one(value, { locale })
    : m.session_list_still_pending_other(value, { locale });
}
