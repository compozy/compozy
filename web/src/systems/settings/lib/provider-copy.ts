import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { isSingular } from "@/lib/plural";
import type { ProviderStateView } from "./provider-state";
import { effectiveProviderVertexAuth, isProviderVertexEnabled } from "./provider-vertex";
import type { ProviderVertexAuth, SettingsProviderEntry } from "../types";

function credentialReference(provider: SettingsProviderEntry): string {
  return (
    provider.credentials?.find(credential => credential.required)?.secret_ref ??
    provider.settings.credential_slots?.find(credential => credential.required)?.secret_ref ??
    ""
  ).trim();
}

/** Plain-language label for a Vertex AI authentication mode. */
export function providerVertexAuthLabel(
  auth: ProviderVertexAuth,
  locale: Locale = getLocale()
): string {
  return auth === "api_key"
    ? m.settings_providers_vertex_express({}, { locale })
    : m.settings_providers_vertex_adc({}, { locale });
}

/** Plain-language sign-in summary derived from both auth mode and real credential source. */
export function providerAuthSummary(
  provider: SettingsProviderEntry,
  locale: Locale = getLocale()
): string {
  if (isProviderVertexEnabled(provider.settings.vertex)) {
    return effectiveProviderVertexAuth(provider.settings.vertex) === "api_key"
      ? m.settings_providers_vertex_summary_express({}, { locale })
      : m.settings_providers_vertex_summary_adc({}, { locale });
  }
  const mode = provider.auth_status?.mode?.trim() || provider.settings.auth_mode?.trim();
  if (mode === "bound_secret") {
    const secretRef = credentialReference(provider);
    if (secretRef.startsWith("env:")) {
      const envName = secretRef.slice("env:".length).trim();
      return envName
        ? m.settings_providers_uses_env_name_from_the_environment({ env_name: envName }, { locale })
        : m.settings_providers_uses_an_environment_variable({}, { locale });
    }
    if (secretRef.startsWith("vault:"))
      return m.settings_providers_key_stored_in_vault({}, { locale });
    return m.settings_providers_credential_binding_needs_attention({}, { locale });
  }
  if (mode === "none" || provider.auth_status?.state === "none")
    return m.settings_providers_no_sign_in_needed({}, { locale });
  if (mode === "native_cli" || !mode) {
    switch (provider.auth_status?.state) {
      case "authenticated":
        return m.settings_providers_signed_in_with_the_local_cli({}, { locale });
      case "needs_login":
        return m.settings_providers_sign_in_with_the_local_cli({}, { locale });
      case "unknown":
      case undefined:
        return m.settings_providers_local_sign_in_not_verified({}, { locale });
      default:
        return m.settings_providers_local_sign_in_unavailable({}, { locale });
    }
  }
  return m.settings_providers_authentication_mode_not_recognized({}, { locale });
}

export function providerStatusCopy(
  state: ProviderStateView,
  modelCount: number,
  locale: Locale = getLocale()
): { label: string; tone: ProviderStateView["tone"] } {
  if (state.label === "installed" && modelCount > 0) {
    const models = isSingular(modelCount, locale)
      ? m.settings_providers_models_one({ count: modelCount }, { locale })
      : m.settings_providers_models_many({ count: modelCount }, { locale });
    return {
      label: m.settings_providers_ready_with_models({ models }, { locale }),
      tone: state.tone,
    };
  }
  return { label: state.display, tone: state.tone };
}

const AUTH_STATE_LABEL = (locale: Locale): Record<string, string> => ({
  get authenticated() {
    return m.settings_providers_signed_in({}, { locale });
  },
  get needs_login() {
    return m.settings_providers_needs_sign_in({}, { locale });
  },
  get missing_cli() {
    return m.settings_providers_app_not_installed({}, { locale });
  },
  get missing_credential() {
    return m.settings_providers_key_missing({}, { locale });
  },
  get none() {
    return m.settings_providers_no_sign_in_needed({}, { locale });
  },
  get unknown() {
    return m.settings_providers_not_verified({}, { locale });
  },
});

/** Plain label for a raw `auth_status.state` value; unknown values read as unavailable. */
export function providerAuthStateLabel(
  state: string,
  locale: Locale = getLocale(),
  unverified = false
): string {
  if (unverified && state.trim() === "authenticated") {
    return m.settings_providers_access_unverified({}, { locale });
  }
  return AUTH_STATE_LABEL(locale)[state.trim()] ?? m.settings_providers_unavailable({}, { locale });
}
