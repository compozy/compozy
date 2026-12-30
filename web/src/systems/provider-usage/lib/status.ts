import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { ProviderUsageApiError } from "../adapters/provider-usage-error";
import type { ProviderUsageTarget } from "../types";

import { providerUsageReason } from "./error-reason";
import { formatWait, parseTime } from "./format";

export function providerUsageErrorMessage(error: Error, locale: Locale): string {
  return error instanceof ProviderUsageApiError && error.code === "provider_usage_unavailable"
    ? m.web_core_provider_usage_unavailable({}, { locale })
    : error.message;
}

/**
 * The one step a row can offer. `configure` opens the provider usage settings;
 * Allow saves consent, while Try again and Refresh request explicit collection.
 */
export type ProviderUsageRowAction = "allow_keychain" | "retry" | "refresh" | "configure";

export interface ProviderUsageStatusAction {
  kind: ProviderUsageRowAction;
  label: string;
}

export interface ProviderUsageStatusPresentation {
  /** The operator must act; without it, the text only informs. */
  warn: boolean;
  text: string;
  action: ProviderUsageStatusAction | null;
  /** A second line: where to approve, or the provider's own error. */
  note: string | null;
}

export interface DescribeStatusOptions {
  locale?: Locale;
  now: number;
  /** The daemon runs on macOS, where Claude uses the Keychain. */
  isMacHost: boolean;
  /** This client reaches the daemon remotely (gateway): consent prompts happen on the host. */
  remoteClient?: boolean;
}

const tryAgain = (locale: Locale): ProviderUsageStatusAction => ({
  kind: "retry",
  label: m.web_core_try_again({}, { locale }),
});

const refresh = (locale: Locale): ProviderUsageStatusAction => ({
  kind: "refresh",
  label: m.web_core_refresh({}, { locale }),
});

function presentation(
  text: string,
  options: Partial<Omit<ProviderUsageStatusPresentation, "text">> = {}
): ProviderUsageStatusPresentation {
  return { warn: false, action: null, note: null, ...options, text };
}

function describeNeedsConsent(
  target: ProviderUsageTarget,
  options: DescribeStatusOptions,
  locale: Locale
): ProviderUsageStatusPresentation {
  const code = target.error?.code;
  const note =
    options.remoteClient && options.isMacHost
      ? m.web_core_approve_on_the_host_mac_open_compozyos_there({}, { locale })
      : null;
  if (code === "keychain_token_expired" || code === "keychain_read_timeout") {
    return presentation(
      providerUsageReason(target.error, locale) ||
        m.web_core_refresh_to_reload_your_claude_login({}, { locale }),
      { warn: true, action: refresh(locale), note }
    );
  }
  const denied = code === "keychain_denied";
  // Off macOS the Keychain does not exist; Antigravity reads the system keyring there, and its own
  // message says so.
  const keyring = !options.isMacHost && target.provider_id === "agy";
  const text = denied
    ? m.web_core_keychain_access_denied({}, { locale })
    : (keyring && providerUsageReason(target.error, locale)) ||
      m.web_core_usage_needs_keychain_login({}, { locale });
  if (!options.isMacHost && !keyring) return presentation(text, { warn: true });
  return presentation(text, {
    warn: true,
    action: denied
      ? tryAgain(locale)
      : { kind: "allow_keychain", label: m.web_core_allow({}, { locale }) },
    note,
  });
}

function describeRateLimited(
  target: ProviderUsageTarget,
  now: number,
  locale: Locale
): ProviderUsageStatusPresentation {
  const wait = formatWait(parseTime(target.error?.retry_after), now, locale);
  return wait
    ? presentation(m.web_core_usage_readings_limited_until({ wait }, { locale }))
    : presentation(m.web_core_usage_readings_limited({}, { locale }), {
        action: tryAgain(locale),
      });
}

function describeError(
  target: ProviderUsageTarget,
  locale: Locale
): ProviderUsageStatusPresentation {
  const message = providerUsageReason(target.error, locale);
  const text = m.web_core_couldnt_load_usage({}, { locale });
  const keyring = target.provider_id === "agy" && target.error?.code === "provider_unavailable";
  if (keyring && message) return presentation(message, { warn: true, action: tryAgain(locale) });
  return presentation(text, {
    warn: true,
    action: tryAgain(locale),
    note: message && message !== text ? message : null,
  });
}

/** The daemon names configuration as the fix (no plan, keyring store, turned off). */
function describeQuiet(
  target: ProviderUsageTarget,
  fallback: string,
  locale: Locale
): ProviderUsageStatusPresentation {
  return presentation(providerUsageReason(target.error, locale) || fallback, {
    action:
      target.error?.action === "configure"
        ? { kind: "configure", label: m.web_core_open_settings({}, { locale }) }
        : null,
  });
}

/**
 * Status → reason and next step, per target. `ok` rows need no words and
 * return `null`. Sign-in happens outside CompozyOS, so those rows carry text
 * and no button; a `configure` row links to settings.
 */
export function describeProviderUsageStatus(
  target: ProviderUsageTarget,
  options: DescribeStatusOptions,
  locale: Locale = options.locale ?? getLocale()
): ProviderUsageStatusPresentation | null {
  switch (target.status) {
    case "ok":
      return null;
    case "refreshing":
      return presentation(m.web_core_loading({}, { locale }));
    case "stale":
      return presentation(m.web_core_usage_last_reading_failed({}, { locale }), {
        warn: true,
        action: refresh(locale),
        note: providerUsageReason(target.error, locale) || null,
      });
    case "signed_out": {
      const message = providerUsageReason(target.error, locale);
      return presentation(
        message
          ? m.web_core_usage_signed_out_message({ message }, { locale })
          : m.web_core_usage_signed_out({}, { locale })
      );
    }
    case "needs_consent":
      return describeNeedsConsent(target, options, locale);
    case "rate_limited":
      return describeRateLimited(target, options.now, locale);
    case "error":
      return describeError(target, locale);
    case "unsupported":
      return describeQuiet(
        target,
        m.web_core_usage_not_available_for_this_provider({}, { locale }),
        locale
      );
    case "disabled":
      return describeQuiet(target, m.web_core_turned_off_in_settings({}, { locale }), locale);
  }
}

/** Statuses whose windows carry numbers worth drawing. */
export function showsUsageData(target: ProviderUsageTarget): boolean {
  return target.status === "ok" || target.status === "stale";
}

/** Statuses that wait for the operator. Signed out and rate limited only inform. */
export function needsProviderUsageAttention(target: ProviderUsageTarget): boolean {
  return (
    target.status === "needs_consent" || target.status === "error" || target.status === "stale"
  );
}
