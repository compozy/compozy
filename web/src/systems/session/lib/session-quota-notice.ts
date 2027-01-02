import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";

import { limitReturn } from "./limit-fallback";
import { quotaReturn, type QuotaReturn, type SessionQuotaWait } from "./session-quota-wait";

/** The accounts of the provider, when each of them is at its limit. */
export interface SessionQuotaAccounts {
  /** The display name of the provider; `null` until Usage or the catalog gives it. */
  provider: string | null;
  /** How many accounts are at their limit; `null` when another state is possible. */
  count: number | null;
}

export interface SessionQuotaNoticeView {
  title: string;
  text: string;
  /** Work starts now: the notice shows progress in place of the wait mark. */
  busy: boolean;
  /** A wait or a kept message exists that the operator can stop. */
  cancelable: boolean;
}

function cause({ provider, count }: SessionQuotaAccounts, locale: Locale): string {
  if (provider === null) return m.transcript_quota_cause_unnamed({}, { locale });
  if (count === null) return m.transcript_quota_cause({ provider }, { locale });
  return count === 1
    ? m.transcript_quota_cause_one({ provider }, { locale })
    : m.transcript_quota_cause_all({ count, provider }, { locale });
}

function sessionReturn(back: QuotaReturn, locale: Locale): string {
  switch (back.kind) {
    case "in":
      return m.transcript_quota_continues_in({ time: back.time }, { locale });
    case "soon":
      return m.transcript_quota_continues_soon({}, { locale });
    case "unknown":
      return m.transcript_quota_continues_unknown({}, { locale });
  }
}

function messageReturn(back: QuotaReturn, locale: Locale): string {
  switch (back.kind) {
    case "in":
      return m.transcript_quota_message_in({ time: back.time }, { locale });
    case "soon":
      return m.transcript_quota_message_soon({}, { locale });
    case "unknown":
      return m.transcript_quota_message_unknown({}, { locale });
  }
}

/** Each model of the list is at its limit, so the time belongs to the work and to no account. */
function allLimitedReturn(wait: SessionQuotaWait, now: number, locale: Locale): string {
  const back = limitReturn(wait.next_selection_at, now, locale);
  const message = wait.message_waiting;
  switch (back.kind) {
    case "clock":
      return message
        ? m.transcript_limit_all_message_clock({ time: back.time }, { locale })
        : m.transcript_limit_all_continues_clock({ time: back.time }, { locale });
    case "date":
      return message
        ? m.transcript_limit_all_message_date({ time: back.time }, { locale })
        : m.transcript_limit_all_continues_date({ time: back.time }, { locale });
    case "past":
      return message
        ? m.transcript_quota_message_soon({}, { locale })
        : m.transcript_quota_continues_soon({}, { locale });
    case "unknown":
      return message
        ? m.transcript_limit_all_message_unknown({}, { locale })
        : m.transcript_limit_all_continues_unknown({}, { locale });
  }
}

function allLimitedWithoutResume(wait: SessionQuotaWait, now: number, locale: Locale): string {
  const back = limitReturn(wait.next_selection_at, now, locale);
  switch (back.kind) {
    case "clock":
      return m.transcript_limit_all_off_clock({ time: back.time }, { locale });
    case "date":
      return m.transcript_limit_all_off_date({ time: back.time }, { locale });
    case "past":
      return m.transcript_limit_all_off_soon({}, { locale });
    case "unknown":
      return m.transcript_limit_all_off_unknown({}, { locale });
  }
}

function returnWithoutResume(back: QuotaReturn, locale: Locale): string {
  switch (back.kind) {
    case "in":
      return m.transcript_quota_off_in({ time: back.time }, { locale });
    case "soon":
      return m.transcript_quota_off_soon({}, { locale });
    case "unknown":
      return m.transcript_quota_off_unknown({}, { locale });
  }
}

/** The words of the session notice for each state of a quota wait. */
export function sessionQuotaNotice(
  wait: SessionQuotaWait,
  accounts: SessionQuotaAccounts,
  now: number,
  locale: Locale
): SessionQuotaNoticeView {
  const back = quotaReturn(wait.until, now, locale);
  switch (wait.state) {
    case "continuing":
      return {
        title: m.transcript_quota_continuing_title({}, { locale }),
        text: m.transcript_quota_continuing({}, { locale }),
        busy: true,
        cancelable: false,
      };
    case "attempts_ended": {
      const provider = accounts.provider ?? m.transcript_quota_the_provider({}, { locale });
      return {
        title: m.transcript_quota_ended_title({}, { locale }),
        text: wait.message_waiting
          ? m.transcript_quota_ended_message({ provider }, { locale })
          : m.transcript_quota_ended({ provider }, { locale }),
        busy: false,
        cancelable: true,
      };
    }
    case "resume_off":
      return {
        title: m.transcript_quota_off_title({}, { locale }),
        text: [
          wait.all_limited ? m.transcript_limit_all({}, { locale }) : cause(accounts, locale),
          wait.all_limited
            ? allLimitedWithoutResume(wait, now, locale)
            : returnWithoutResume(back, locale),
          wait.message_waiting ? m.transcript_quota_off_message({}, { locale }) : null,
        ]
          .filter(sentence => sentence !== null)
          .join(" "),
        busy: false,
        // The daemon counts an attempt only for a wait that it keeps, so zero has nothing to stop.
        cancelable: wait.attempt > 0,
      };
    default:
      return {
        title: m.transcript_quota_title({}, { locale }),
        text: wait.all_limited
          ? `${m.transcript_limit_all({}, { locale })} ${allLimitedReturn(wait, now, locale)}`
          : wait.message_waiting
            ? messageReturn(back, locale)
            : `${cause(accounts, locale)} ${sessionReturn(back, locale)}`,
        busy: false,
        cancelable: true,
      };
  }
}
