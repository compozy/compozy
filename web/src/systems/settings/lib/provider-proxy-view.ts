import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import type { PillTone } from "@compozy/ui";

import { isSingular } from "@/lib/plural";
import {
  formatWait,
  parseTime,
  type ProviderProxyProviderStatus,
  type ProviderProxyStatus,
} from "@/systems/provider-usage";

import type { SettingsProviderEntry } from "../types";
import { canUseProviderProxy, usesOwnProviderKey } from "./provider-proxy";
import { getProviderStateView, type ProviderStateView } from "./provider-state";

/** The one step of a state: contact the proxy again, or open the form at a key. */
export type ProviderProxyStep = "check" | "client_key" | "management_key";

export interface ProviderProxyNotice {
  tone: "info" | "warning";
  title: string;
  detail: string;
  step: ProviderProxyStep;
  stepLabel: string;
}

export interface ProviderProxyStateView {
  tone: PillTone;
  label: string;
  /** What the operator must repair. Connected, off and checking have nothing to repair. */
  notice: ProviderProxyNotice | null;
}

/** The state of the proxy itself, with the one step that repairs it. */
export function providerProxyStateView(
  status: ProviderProxyStatus,
  locale: Locale = getLocale()
): ProviderProxyStateView {
  const check = {
    step: "check",
    stepLabel: m.settings_providers_proxy_check_now({}, { locale }),
  } as const;
  switch (status.state) {
    case "off":
      return {
        tone: "neutral",
        label: m.settings_providers_proxy_state_off({}, { locale }),
        notice: null,
      };
    case "checking":
      return {
        tone: "info",
        label: m.settings_providers_proxy_checking({}, { locale }),
        notice: null,
      };
    case "connected":
      return {
        tone: "success",
        label: m.settings_providers_proxy_state_connected({}, { locale }),
        notice: status.has_management_key
          ? null
          : {
              tone: "info",
              title: m.settings_providers_proxy_needs_management_key({}, { locale }),
              detail: m.settings_providers_proxy_needs_management_key_detail({}, { locale }),
              step: "management_key",
              stepLabel: m.settings_providers_proxy_add_management_key({}, { locale }),
            },
      };
    case "client_key_refused": {
      const label = m.settings_providers_proxy_state_client_key_refused({}, { locale });
      return {
        tone: "destructive",
        label,
        notice: {
          tone: "warning",
          title: label,
          detail: m.settings_providers_proxy_client_key_refused_detail({}, { locale }),
          step: "client_key",
          stepLabel: m.settings_providers_proxy_enter_client_key({}, { locale }),
        },
      };
    }
    case "management_key_refused": {
      const label = m.settings_providers_proxy_state_management_key_refused({}, { locale });
      return {
        tone: "warning",
        label,
        notice: {
          tone: "warning",
          title: label,
          detail: m.settings_providers_proxy_management_key_refused_detail({}, { locale }),
          step: "management_key",
          stepLabel: m.settings_providers_proxy_enter_management_key({}, { locale }),
        },
      };
    }
    case "update_required": {
      const label = m.settings_providers_proxy_state_update_required({}, { locale });
      return {
        tone: "warning",
        label,
        notice: {
          tone: "warning",
          title: label,
          detail: m.settings_providers_proxy_update_required_detail({}, { locale }),
          ...check,
        },
      };
    }
    case "unreachable":
      return {
        tone: "destructive",
        label: m.settings_providers_proxy_state_unreachable({}, { locale }),
        notice: {
          tone: "warning",
          title: m.settings_providers_proxy_does_not_answer({}, { locale }),
          detail: m.settings_providers_proxy_unreachable_detail({}, { locale }),
          ...check,
        },
      };
  }
}

function accountsAvailable(
  { pool }: ProviderProxyProviderStatus,
  locale: Locale = getLocale()
): string {
  const counts = {
    available: pool.accounts_available.toLocaleString(locale),
    total: pool.accounts_total.toLocaleString(locale),
  };
  return isSingular(pool.accounts_total, locale)
    ? m.settings_providers_proxy_accounts_available_one(counts, { locale })
    : m.settings_providers_proxy_accounts_available_many(counts, { locale });
}

/** "Through the provider proxy · 3 of 5 accounts". The count is absent while it is not known. */
export function providerProxyRouteSummary(
  { pool }: ProviderProxyProviderStatus,
  locale: Locale = getLocale()
): string {
  if (pool.accounts_total === 0) return m.settings_providers_proxy_route({}, { locale });
  const counts = {
    available: pool.accounts_available.toLocaleString(locale),
    total: pool.accounts_total.toLocaleString(locale),
  };
  return isSingular(pool.accounts_total, locale)
    ? m.settings_providers_proxy_route_accounts_one(counts, { locale })
    : m.settings_providers_proxy_route_accounts_many(counts, { locale });
}

export interface ProviderProxyRowView {
  id: string;
  name: string;
  /** The route, then what the proxy says about the accounts. */
  facts: string[];
  /** Why the row needs the operator, or why the provider does not use the proxy. */
  note: string | null;
  /** The command that removes the custom command, with its key. */
  command: string | null;
  canUseProxy: boolean;
}

/** Only the management key shows the accounts, so without it a count of zero says nothing. */
function hasNoAccount(status: ProviderProxyStatus, { pool }: ProviderProxyProviderStatus): boolean {
  return status.state === "connected" && status.has_management_key && pool.accounts_total === 0;
}

function rowFacts(
  status: ProviderProxyStatus,
  provider: ProviderProxyProviderStatus,
  now: number,
  locale: Locale
): string[] {
  if (provider.active_route === "custom_command") {
    return [m.settings_providers_proxy_custom_command({}, { locale })];
  }
  const facts = [
    provider.active_route === "proxy"
      ? m.settings_providers_proxy_route({}, { locale })
      : m.settings_providers_proxy_direct({}, { locale }),
  ];
  if (!status.enabled) return facts;
  if (provider.pool.accounts_total > 0) facts.push(accountsAvailable(provider, locale));
  const wait =
    provider.pool.state === "waiting"
      ? formatWait(parseTime(provider.pool.reopens_at), now, locale)
      : null;
  if (wait) facts.push(m.settings_providers_proxy_first_returns({ wait }, { locale }));
  if (provider.active_route === "proxy" && provider.pool.state === "no_account") {
    facts.push(m.settings_providers_proxy_no_account_signed_in({}, { locale }));
  }
  return facts;
}

function rowNote(
  status: ProviderProxyStatus,
  provider: ProviderProxyProviderStatus,
  entry: SettingsProviderEntry | undefined,
  locale: Locale
): string | null {
  if (!status.enabled) return null;
  if (provider.command_override) {
    return provider.active_route === "proxy"
      ? m.settings_providers_proxy_custom_command_routed({}, { locale })
      : m.settings_providers_proxy_custom_command_kept({}, { locale });
  }
  if (provider.active_route === "proxy") {
    if (provider.pool.state === "no_account") {
      return m.settings_providers_proxy_sign_in_in_proxy({}, { locale });
    }
    return status.warnings.includes(`${provider.provider_id}_needs_sign_in`)
      ? m.settings_providers_proxy_account_needs_sign_in({}, { locale })
      : null;
  }
  if (usesOwnProviderKey(entry)) return m.settings_providers_proxy_own_key({}, { locale });
  if (provider.provider_id === "agy" && status.warnings.includes("agy_no_models")) {
    return m.settings_providers_proxy_agy_no_models({}, { locale });
  }
  if (provider.route === "automatic") {
    return m.settings_providers_proxy_agy_unavailable({}, { locale });
  }
  return hasNoAccount(status, provider)
    ? m.settings_providers_proxy_no_account_for_provider({}, { locale })
    : null;
}

export function providerProxyName(id: string, entry: SettingsProviderEntry | undefined): string {
  return entry?.settings.display_name?.trim() || id;
}

/** One row for each provider that can use the proxy. */
export function providerProxyRows(
  status: ProviderProxyStatus,
  entries: readonly SettingsProviderEntry[],
  now: number,
  locale: Locale = getLocale()
): ProviderProxyRowView[] {
  return status.providers.map(provider => {
    const id = provider.provider_id;
    const entry = entries.find(({ name }) => name === id);
    return {
      id,
      name: providerProxyName(id, entry),
      facts: rowFacts(status, provider, now, locale),
      note: rowNote(status, provider, entry, locale),
      command:
        status.enabled && provider.command_override
          ? `compozy config unset providers.${id}.command`
          : null,
      canUseProxy: canUseProviderProxy(status, provider, entry),
    };
  });
}

export interface ProviderProxyExceptionView {
  id: string;
  name: string;
  /** Why this provider cannot change its route, or null when it can. */
  locked: string | null;
}

/** The providers of the exceptions. One that cannot use the proxy stays on its direct sign-in. */
export function providerProxyExceptions(
  status: ProviderProxyStatus,
  entries: readonly SettingsProviderEntry[],
  locale: Locale = getLocale()
): ProviderProxyExceptionView[] {
  return status.providers.map(provider => {
    const id = provider.provider_id;
    const entry = entries.find(({ name }) => name === id);
    const locked = usesOwnProviderKey(entry)
      ? m.settings_providers_proxy_own_key({}, { locale })
      : provider.route === "direct" && hasNoAccount(status, provider)
        ? m.settings_providers_proxy_no_account_for_provider({}, { locale })
        : null;
    return { id, name: providerProxyName(id, entry), locked };
  });
}

/** How a card and a detail show a provider that uses the proxy, in place of its own sign-in. */
export interface ProviderProxyRouteView {
  /** Replaces the sign-in state. A provider without its program keeps its own state. */
  state: ProviderStateView;
  /** Replaces the sign-in line. */
  summary: string;
}

function routeState(
  status: ProviderProxyStatus,
  provider: ProviderProxyProviderStatus,
  now: number,
  locale: Locale
): Pick<ProviderStateView, "tone" | "label" | "display" | "hint"> {
  const proxy = providerProxyStateView(status, locale);
  // Without the client key, the proxy or the needed version, no session of the provider starts.
  if (["unreachable", "client_key_refused", "update_required"].includes(status.state)) {
    return {
      tone: proxy.tone,
      label: "auth-unavailable",
      display: proxy.notice?.title ?? proxy.label,
      hint: proxy.notice?.detail ?? null,
    };
  }
  if (status.state === "checking") {
    return { tone: proxy.tone, label: "auth-unknown", display: proxy.label, hint: null };
  }
  if (provider.pool.state === "no_account") {
    return {
      tone: "warning",
      label: "needs-sign-in",
      display: m.settings_providers_proxy_no_account_signed_in({}, { locale }),
      hint: m.settings_providers_proxy_sign_in_in_proxy({}, { locale }),
    };
  }
  if (provider.pool.state === "waiting") {
    const wait = formatWait(parseTime(provider.pool.reopens_at), now, locale);
    return {
      tone: "warning",
      label: "auth-unavailable",
      display: wait
        ? m.settings_providers_proxy_waiting_until({ wait }, { locale })
        : m.settings_providers_proxy_waiting({}, { locale }),
      hint: null,
    };
  }
  // The daemon counted the accounts and none is available, for a reason that is not quota. A count
  // of zero accounts says only that the inventory is hidden.
  if (provider.pool.accounts_total > 0 && provider.pool.accounts_available === 0) {
    return {
      tone: "warning",
      label: "auth-unavailable",
      display: m.settings_providers_unavailable({}, { locale }),
      hint: null,
    };
  }
  return {
    tone: "success",
    label: "installed",
    display: m.settings_providers_ready({}, { locale }),
    hint: null,
  };
}

/** Null for a provider that keeps its own sign-in, and for one that is off. */
export function providerProxyRouteView(
  status: ProviderProxyStatus | undefined,
  entry: SettingsProviderEntry,
  now: number,
  locale: Locale = getLocale()
): ProviderProxyRouteView | null {
  const provider = status?.providers.find(
    ({ provider_id, active_route }) => provider_id === entry.name && active_route === "proxy"
  );
  if (!status || !provider) return null;
  const own = getProviderStateView(entry, locale);
  if (own.label === "disabled") return null;
  const summary = providerProxyRouteSummary(provider, locale);
  if (own.label === "binary-missing") return { state: own, summary };
  // The sign-in of this provider is in the proxy, so its card has nothing to set up here.
  const cta = {
    label: m.settings_providers_edit_settings({}, { locale }),
    intent: "edit",
  } as const;
  return { state: { ...routeState(status, provider, now, locale), cta }, summary };
}
