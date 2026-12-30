import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";

import type { ProviderUsageError } from "../types";

type Sentence = (inputs: Record<string, never>, options: { locale: Locale }) => string;

/** Why the daemon cannot use the provider proxy, by the code of `GET /api/provider-proxy`. */
const PROXY_REASONS: Readonly<Record<string, Sentence>> = {
  provider_proxy_unreachable: m.web_core_usage_reason_proxy_unreachable,
  provider_proxy_management_key_refused: m.web_core_usage_reason_proxy_management_key_refused,
  provider_proxy_client_key_refused: m.web_core_usage_reason_proxy_client_key_refused,
  provider_proxy_update_required: m.web_core_usage_reason_proxy_update_required,
  provider_proxy_address_not_allowed: m.web_core_usage_reason_proxy_address_not_allowed,
};

/** The sentences of the proxy that a usage read carries under a general code. */
const PROXY_SENTENCES: readonly Sentence[] = [
  ...Object.values(PROXY_REASONS),
  m.web_core_usage_reason_proxy_needs_key,
];

/** One sentence that the daemon writes for a code, and the same sentence for the operator. */
interface KnownSentence {
  code: string;
  /** The daemon's sentence. Its groups are the names, commands or times that both have. */
  pattern: RegExp;
  write: (locale: Locale, subject: string, detail: string | undefined) => string;
}

/** `internal/providerusage/errors.go` owns the English of each code. */
const KNOWN_SENTENCES: readonly KnownSentence[] = [
  {
    code: "auth_missing",
    pattern: /^Sign in (?:with|to the) (.+) to read usage$/,
    write: (locale, provider) => m.web_core_usage_reason_sign_in({ provider }, { locale }),
  },
  {
    code: "auth_missing",
    pattern: /^Sign in to Gemini CLI with a work or school account\./,
    write: locale => m.web_core_usage_reason_gemini_sign_in({}, { locale }),
  },
  {
    code: "auth_expired",
    pattern: /^Run (.+) to (?:refresh your login|sign in again)$/,
    write: (locale, provider) => m.web_core_usage_reason_sign_in_again({ provider }, { locale }),
  },
  {
    code: "auth_scope",
    pattern: /^This (.+) login can't read usage\. (?:Sign in with|Run) (.+) to .+\.$/,
    write: (locale, provider, command = provider) =>
      m.web_core_usage_reason_sign_in_scope({ provider, command }, { locale }),
  },
  {
    code: "auth_store_unsupported",
    pattern: /^Codex keeps its login in the system keyring;/,
    write: locale => m.web_core_usage_reason_codex_keyring({}, { locale }),
  },
  {
    code: "keychain_read_timeout",
    pattern: /^Background Keychain read timed out;/,
    write: locale => m.web_core_usage_reason_keychain_timeout({}, { locale }),
  },
  {
    code: "keychain_token_expired",
    pattern: /^Refresh to reload your Claude login$/,
    write: locale => m.web_core_refresh_to_reload_your_claude_login({}, { locale }),
  },
  {
    code: "provider_rate_limited",
    pattern: /^Rate limited by (.+?)(?: · retry after (\d{2}:\d{2}))?$/,
    write: (locale, provider, time) =>
      time
        ? m.web_core_usage_reason_rate_limited_until({ provider, time }, { locale })
        : m.web_core_usage_reason_rate_limited({ provider }, { locale }),
  },
  {
    code: "provider_unavailable",
    pattern: /^(.+) usage service is unavailable$/,
    write: (locale, provider) => m.web_core_usage_reason_unavailable({ provider }, { locale }),
  },
  {
    code: "network_error",
    pattern: /^Couldn't reach (.+)$/,
    write: (locale, provider) => m.web_core_usage_reason_unreachable({ provider }, { locale }),
  },
  {
    code: "parse_error",
    pattern: /^Unexpected response from (.+)$/,
    write: (locale, provider) =>
      m.web_core_usage_reason_unexpected_response({ provider }, { locale }),
  },
  {
    code: "no_collector",
    pattern: /^Usage not available for this provider$/,
    write: locale => m.web_core_usage_not_available_for_this_provider({}, { locale }),
  },
  {
    code: "no_plan",
    pattern: /^No coding plan on this key$/,
    write: locale => m.web_core_usage_reason_no_plan({}, { locale }),
  },
  {
    code: "disabled",
    pattern: /^Turned off in settings$/,
    write: locale => m.web_core_turned_off_in_settings({}, { locale }),
  },
];

/** The daemon can name the address of the proxy; the notice around the sentence does not need it. */
const PROXY_ADDRESS = /^The provider proxy at \S+ does not answer\.$/;

function proxySentence(message: string, locale: Locale): string | null {
  if (PROXY_ADDRESS.test(message)) return m.web_core_usage_reason_proxy_unreachable({}, { locale });
  const known = PROXY_SENTENCES.find(sentence => sentence({}, { locale: "en" }) === message);
  return known?.({}, { locale }) ?? null;
}

/**
 * The reason of a failed reading in the operator's language; empty without one. A code can carry a
 * text that the daemon did not write itself, so only its own sentence for that code is replaced.
 */
export function providerUsageReason(
  error: Pick<ProviderUsageError, "code" | "message"> | null,
  locale: Locale
): string {
  const message = error?.message.trim() ?? "";
  if (!error || message === "" || locale === "en") return message;
  for (const { code, pattern, write } of KNOWN_SENTENCES) {
    const match = code === error.code ? pattern.exec(message) : null;
    if (match) return write(locale, match[1] ?? "", match[2]);
  }
  return proxySentence(message, locale) ?? message;
}

/**
 * The reason for one account of the proxy. The operator signs in there, so the commands that a
 * direct sign-in needs do not apply.
 */
export function proxyAccountReason(
  error: ProviderUsageError | null,
  provider: string,
  locale: Locale
): string {
  switch (error?.code) {
    case "auth_expired":
      return m.web_core_usage_reason_proxy_sign_in_refused({ provider }, { locale });
    case "auth_scope":
      return m.web_core_usage_reason_proxy_sign_in_scope({ provider }, { locale });
    default:
      return providerUsageReason(error, locale);
  }
}

/** Why the accounts of the proxy cannot be read: what the daemon says of the proxy, or its text. */
export interface ProviderProxyReason {
  /** The daemon's code for the state of the proxy; `null` while only the usage read answered. */
  code: string | null;
  message: string;
}

export function providerProxyReason(
  { code, message }: ProviderProxyReason,
  locale: Locale
): string {
  const known = code !== null && Object.hasOwn(PROXY_REASONS, code) ? PROXY_REASONS[code] : null;
  return known?.({}, { locale }) ?? proxySentence(message, locale) ?? message;
}
