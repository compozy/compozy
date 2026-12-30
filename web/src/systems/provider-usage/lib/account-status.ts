import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";

import { formatWait } from "./format";
import {
  describeProviderUsageStatus,
  type DescribeStatusOptions,
  type ProviderUsageStatusPresentation,
} from "./status";
import type { ProviderUsageProxyAccount, ProviderUsageRowModel } from "./view-model";

/** "Back in 41m", "Resetting…" once that time has passed, or that the proxy gives no time. */
export function formatReturn(
  returnsAt: number | null,
  now: number,
  locale: Locale = getLocale()
): string {
  if (returnsAt === null) return m.web_core_usage_no_return_time({}, { locale });
  const wait = formatWait(returnsAt, now, locale);
  return wait
    ? m.web_core_usage_back_in({ wait }, { locale })
    : m.web_core_resetting({}, { locale });
}

function describeAccount(
  { state, returnsAt, failure }: ProviderUsageProxyAccount,
  now: number,
  locale: Locale
): ProviderUsageStatusPresentation | null {
  if (state === "needs_sign_in") {
    return {
      warn: true,
      text: m.web_core_usage_proxy_sign_in_again({}, { locale }),
      action: null,
      note: m.web_core_usage_proxy_sign_in_lost({}, { locale }),
    };
  }
  if (state === "off") {
    return {
      warn: false,
      text: m.web_core_usage_proxy_account_off({}, { locale }),
      action: null,
      note: m.web_core_usage_proxy_account_not_used({}, { locale }),
    };
  }
  const waiting = state === "waiting" ? formatReturn(returnsAt, now, locale) : null;
  if (failure === null) {
    return waiting === null ? null : { warn: false, text: waiting, action: null, note: null };
  }
  return {
    warn: true,
    text: [waiting, m.web_core_usage_last_reading_failed({}, { locale })]
      .filter(Boolean)
      .join(" · "),
    action: null,
    note: failure || null,
  };
}

/**
 * The reason and next step of a row. An account of the proxy says what the proxy says about it; the
 * operator fixes it there, so it has no step here.
 */
export function describeProviderUsageRow(
  row: ProviderUsageRowModel,
  options: DescribeStatusOptions,
  locale: Locale = options.locale ?? getLocale()
): ProviderUsageStatusPresentation | null {
  if (row.account) return describeAccount(row.account, options.now, locale);
  if (row.proxied && row.target.status === "ok") {
    return {
      warn: false,
      text: m.web_core_usage_proxy_no_account({}, { locale }),
      action: null,
      note: null,
    };
  }
  return describeProviderUsageStatus(row.target, options, locale);
}
