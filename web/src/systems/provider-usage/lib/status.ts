import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { ProviderUsageApiError } from "../adapters/provider-usage-error";
import type { ProviderUsageTarget } from "../types";

import { formatAgo, formatWaitUntil } from "./format";

export function providerUsageErrorMessage(error: Error, locale: Locale): string {
  return error instanceof ProviderUsageApiError && error.code === "provider_usage_unavailable"
    ? m.web_core_provider_usage_unavailable({}, { locale })
    : error.message;
}

/**
 * Row actions the status line can offer. `configure` opens the provider usage
 * settings; Allow saves consent, while Retry and Refresh request explicit collection.
 */
export type ProviderUsageRowAction = "allow_keychain" | "retry" | "refresh" | "configure";

export type ProviderUsageStatusTone = "warning" | "destructive" | "faint";

export interface ProviderUsageStatusAction {
  kind: ProviderUsageRowAction;
  label: string;
}

export interface ProviderUsageStatusPresentation {
  /** `null` = text only (unsupported, disabled): no dot, nothing to fix here. */
  tone: ProviderUsageStatusTone | null;
  /** `ring` marks stale and loading rows by shape, not hue. */
  dotVariant: "solid" | "ring";
  /** One or two words for the collapsed row's trailing cue ("Signed out"). */
  label: string;
  text: string;
  action: ProviderUsageStatusAction | null;
  /** Extra guidance under the line (remote consent). */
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

const RETRY = (locale: Locale): ProviderUsageStatusAction => ({
  kind: "retry",
  get label() {
    return m.web_core_retry({}, { locale });
  },
});
const REFRESH = (locale: Locale): ProviderUsageStatusAction => ({
  kind: "refresh",
  get label() {
    return m.web_core_refresh({}, { locale });
  },
});
const CONFIGURE = (locale: Locale): ProviderUsageStatusAction => ({
  kind: "configure",
  get label() {
    return m.web_core_open_settings({}, { locale });
  },
});

function presentation(
  tone: ProviderUsageStatusTone | null,
  label: string,
  text: string,
  action: ProviderUsageStatusAction | null = null,
  dotVariant: "solid" | "ring" = "solid",
  note: string | null = null
): ProviderUsageStatusPresentation {
  return { tone, dotVariant, label, text, action, note };
}

function messageOr(target: ProviderUsageTarget, fallback: string): string {
  const message = target.error?.message.trim();
  return message ? message : fallback;
}

function describeNeedsConsent(
  target: ProviderUsageTarget,
  options: DescribeStatusOptions,
  locale: Locale = getLocale()
): ProviderUsageStatusPresentation {
  const code = target.error?.code;
  if (code === "keychain_token_expired" || code === "keychain_read_timeout") {
    return presentation(
      "warning",
      m.web_core_needs_refresh({}, { locale }),
      messageOr(target, m.web_core_refresh_to_reload_your_claude_login({}, { locale })),
      REFRESH(locale),
      "solid",
      options.remoteClient && options.isMacHost
        ? m.web_core_approve_on_the_host_mac_open_compozyos_there({}, { locale })
        : null
    );
  }
  const denied = code === "keychain_denied";
  const label = denied
    ? m.web_core_access_denied({}, { locale: options.locale })
    : m.web_core_needs_access({}, { locale });
  const text = denied
    ? m.web_core_keychain_access_denied({}, { locale })
    : messageOr(target, m.web_core_needs_keychain_access({}, { locale }));
  if (!options.isMacHost && target.provider_id !== "agy") {
    return presentation("warning", label, text);
  }
  const action: ProviderUsageStatusAction = {
    kind: denied ? "retry" : "allow_keychain",
    label: denied ? m.web_core_try_again({}, { locale }) : m.web_core_allow({}, { locale }),
  };
  return presentation(
    "warning",
    label,
    text,
    action,
    "solid",
    options.remoteClient && options.isMacHost
      ? m.web_core_approve_on_the_host_mac_open_compozyos_there({}, { locale })
      : null
  );
}

function describeRateLimited(
  target: ProviderUsageTarget,
  now: number,
  locale: Locale = getLocale()
): ProviderUsageStatusPresentation {
  const wait = formatWaitUntil(target.error?.retry_after ?? null, now, locale);
  const text = wait
    ? m.web_core_rate_limited_retry_in_wait({ wait }, { locale })
    : messageOr(target, m.web_core_rate_limited({}, { locale }));
  return presentation("warning", m.web_core_rate_limited({}, { locale }), text, RETRY(locale));
}

/** The daemon names configuration as the fix (no plan, keyring store, turned off). */
function configureAction(
  target: ProviderUsageTarget,
  locale: Locale = getLocale()
): ProviderUsageStatusAction | null {
  return target.error?.action === "configure" ? CONFIGURE(locale) : null;
}

function describeStale(
  target: ProviderUsageTarget,
  now: number,
  locale: Locale = getLocale()
): ProviderUsageStatusPresentation {
  const ago = formatAgo(target.measured_at, now, locale);
  const text = ago
    ? m.web_core_stale_updated_ago({ ago }, { locale })
    : m.web_core_stale({}, { locale });
  const action = target.error?.action === "refresh" ? REFRESH(locale) : RETRY(locale);
  return presentation("faint", m.web_core_stale({}, { locale }), text, action, "ring");
}

/**
 * Status → reason and next step, per the `_dx.md` per-target table. `ok` rows
 * need no status line and return `null`. Sign-in happens outside CompozyOS,
 * so those rows carry text and no button; a `configure` row links to settings.
 */
export function describeProviderUsageStatus(
  target: ProviderUsageTarget,
  options: DescribeStatusOptions,
  locale: Locale = getLocale()
): ProviderUsageStatusPresentation | null {
  switch (target.status) {
    case "ok":
      return null;
    case "refreshing":
      return presentation(
        "faint",
        m.web_core_loading({}, { locale }),
        m.web_core_loading({}, { locale }),
        null,
        "ring"
      );
    case "stale":
      return describeStale(target, options.now, locale);
    case "signed_out": {
      const message = target.error?.message.trim();
      return presentation(
        "faint",
        m.web_core_signed_out({}, { locale }),
        message
          ? m.web_core_signed_out_message({ message }, { locale })
          : m.web_core_signed_out({}, { locale })
      );
    }
    case "needs_consent":
      return describeNeedsConsent(target, options, locale);
    case "rate_limited":
      return describeRateLimited(target, options.now, locale);
    case "error": {
      const text =
        target.provider_id === "agy" && target.error?.code === "provider_unavailable"
          ? messageOr(target, m.web_core_couldnt_load_usage({}, { locale }))
          : m.web_core_couldnt_load_usage({}, { locale });
      return presentation(
        "destructive",
        m.web_core_couldnt_load({}, { locale }),
        text,
        RETRY(locale)
      );
    }
    case "unsupported":
      return presentation(
        null,
        m.web_core_unavailable({}, { locale }),
        messageOr(target, m.web_core_usage_not_available_for_this_provider({}, { locale })),
        configureAction(target, locale)
      );
    case "disabled":
      return presentation(
        null,
        m.web_core_turned_off({}, { locale }),
        messageOr(target, m.web_core_turned_off_in_settings({}, { locale })),
        configureAction(target, locale)
      );
  }
}

/** Statuses whose windows carry numbers worth drawing. */
export function showsUsageData(target: ProviderUsageTarget): boolean {
  return target.status === "ok" || target.status === "stale";
}
