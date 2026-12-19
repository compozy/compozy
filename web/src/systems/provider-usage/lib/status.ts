import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import type { ProviderUsageTarget } from "../types";

import { formatAgo, formatWaitUntil } from "./format";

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

const RETRY: ProviderUsageStatusAction = {
  kind: "retry",
  get label() {
    return m.web_core_retry();
  },
};
const REFRESH: ProviderUsageStatusAction = {
  kind: "refresh",
  get label() {
    return m.web_core_refresh();
  },
};
const CONFIGURE: ProviderUsageStatusAction = {
  kind: "configure",
  get label() {
    return m.web_core_open_settings();
  },
};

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
  options: DescribeStatusOptions
): ProviderUsageStatusPresentation {
  const code = target.error?.code;
  if (code === "keychain_token_expired" || code === "keychain_read_timeout") {
    return presentation(
      "warning",
      m.web_core_needs_refresh(),
      messageOr(target, m.web_core_refresh_to_reload_your_claude_login()),
      REFRESH,
      "solid",
      options.remoteClient && options.isMacHost
        ? m.web_core_approve_on_the_host_mac_open_compozyos_there()
        : null
    );
  }
  const denied = code === "keychain_denied";
  const label = denied
    ? m.web_core_access_denied({}, { locale: options.locale })
    : m.web_core_needs_access();
  const text = denied
    ? m.web_core_keychain_access_denied()
    : messageOr(target, m.web_core_needs_keychain_access());
  if (!options.isMacHost && target.provider_id !== "agy") {
    return presentation("warning", label, text);
  }
  const action: ProviderUsageStatusAction = {
    kind: denied ? "retry" : "allow_keychain",
    label: denied ? m.web_core_try_again() : m.web_core_allow(),
  };
  return presentation(
    "warning",
    label,
    text,
    action,
    "solid",
    options.remoteClient && options.isMacHost
      ? m.web_core_approve_on_the_host_mac_open_compozyos_there()
      : null
  );
}

function describeRateLimited(
  target: ProviderUsageTarget,
  now: number
): ProviderUsageStatusPresentation {
  const wait = formatWaitUntil(target.error?.retry_after ?? null, now);
  const text = wait
    ? m.web_core_rate_limited_retry_in_wait({ wait })
    : messageOr(target, m.web_core_rate_limited());
  return presentation("warning", m.web_core_rate_limited(), text, RETRY);
}

/** The daemon names configuration as the fix (no plan, keyring store, turned off). */
function configureAction(target: ProviderUsageTarget): ProviderUsageStatusAction | null {
  return target.error?.action === "configure" ? CONFIGURE : null;
}

function describeStale(target: ProviderUsageTarget, now: number): ProviderUsageStatusPresentation {
  const ago = formatAgo(target.measured_at, now);
  const text = ago ? m.web_core_stale_updated_ago({ ago }) : m.web_core_stale();
  const action = target.error?.action === "refresh" ? REFRESH : RETRY;
  return presentation("faint", m.web_core_stale(), text, action, "ring");
}

/**
 * Status → reason and next step, per the `_dx.md` per-target table. `ok` rows
 * need no status line and return `null`. Sign-in happens outside CompozyOS,
 * so those rows carry text and no button; a `configure` row links to settings.
 */
export function describeProviderUsageStatus(
  target: ProviderUsageTarget,
  options: DescribeStatusOptions
): ProviderUsageStatusPresentation | null {
  switch (target.status) {
    case "ok":
      return null;
    case "refreshing":
      return presentation("faint", m.web_core_loading(), m.web_core_loading(), null, "ring");
    case "stale":
      return describeStale(target, options.now);
    case "signed_out": {
      const message = target.error?.message.trim();
      return presentation(
        "faint",
        m.web_core_signed_out(),
        message ? m.web_core_signed_out_message({ message }) : m.web_core_signed_out()
      );
    }
    case "needs_consent":
      return describeNeedsConsent(target, options);
    case "rate_limited":
      return describeRateLimited(target, options.now);
    case "error": {
      const text =
        target.provider_id === "agy" && target.error?.code === "provider_unavailable"
          ? messageOr(target, m.web_core_couldnt_load_usage())
          : m.web_core_couldnt_load_usage();
      return presentation("destructive", m.web_core_couldnt_load(), text, RETRY);
    }
    case "unsupported":
      return presentation(
        null,
        m.web_core_unavailable(),
        messageOr(target, m.web_core_usage_not_available_for_this_provider()),
        configureAction(target)
      );
    case "disabled":
      return presentation(
        null,
        m.web_core_turned_off(),
        messageOr(target, m.web_core_turned_off_in_settings()),
        configureAction(target)
      );
  }
}

/** Statuses whose windows carry numbers worth drawing. */
export function showsUsageData(target: ProviderUsageTarget): boolean {
  return target.status === "ok" || target.status === "stale";
}
