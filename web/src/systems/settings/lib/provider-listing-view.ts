import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { providerAuthSummary, providerStatusCopy } from "./provider-copy";
import { getProviderStateView } from "./provider-state";
import type { SettingsProviderEntry } from "../types";

export function providerListingView(provider: SettingsProviderEntry, locale: Locale = getLocale()) {
  const state = getProviderStateView(provider, locale);
  const modelCount = (provider.settings.models?.curated ?? []).length;
  return {
    state,
    status: providerStatusCopy(state, modelCount, locale),
    authSummary: providerAuthSummary(provider, locale),
    displayName: provider.settings.display_name?.trim() || provider.name,
    modelCount,
    actionLabel:
      state.cta.intent === "configure"
        ? m.settings_providers_set_up({}, { locale })
        : m.settings_providers_edit({}, { locale }),
  };
}
