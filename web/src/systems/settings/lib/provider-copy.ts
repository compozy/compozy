import * as m from "@compozy/i18n/messages/settings_providers";
import type { ProviderStateView } from "./provider-state";
import type { SettingsProviderEntry } from "../types";

function credentialReference(provider: SettingsProviderEntry): string {
  return (
    provider.credentials?.find(credential => credential.required)?.secret_ref ??
    provider.settings.credential_slots?.find(credential => credential.required)?.secret_ref ??
    ""
  ).trim();
}

/** Plain-language sign-in summary derived from both auth mode and real credential source. */
export function providerAuthSummary(provider: SettingsProviderEntry): string {
  const mode = provider.auth_status?.mode?.trim() || provider.settings.auth_mode?.trim();
  if (mode === "bound_secret") {
    const secretRef = credentialReference(provider);
    if (secretRef.startsWith("env:")) {
      const envName = secretRef.slice("env:".length).trim();
      return envName
        ? m.settings_providers_uses_env_name_from_the_environment({ env_name: envName })
        : m.settings_providers_uses_an_environment_variable();
    }
    if (secretRef.startsWith("vault:")) return m.settings_providers_key_stored_in_vault();
    return m.settings_providers_credential_binding_needs_attention();
  }
  if (mode === "none" || provider.auth_status?.state === "none")
    return m.settings_providers_no_sign_in_needed();
  if (mode === "native_cli" || !mode) {
    switch (provider.auth_status?.state) {
      case "authenticated":
        return m.settings_providers_signed_in_with_the_local_cli();
      case "needs_login":
        return m.settings_providers_sign_in_with_the_local_cli();
      case "unknown":
      case undefined:
        return m.settings_providers_local_sign_in_not_verified();
      default:
        return m.settings_providers_local_sign_in_unavailable();
    }
  }
  return m.settings_providers_authentication_mode_not_recognized();
}

export function providerStatusCopy(
  state: ProviderStateView,
  modelCount: number
): { label: string; tone: ProviderStateView["tone"] } {
  if (state.label === "installed" && modelCount > 0) {
    return {
      label: m.settings_providers_ready_model_count_models({ model_count: modelCount }),
      tone: state.tone,
    };
  }
  return { label: state.display, tone: state.tone };
}

const AUTH_STATE_LABEL: Record<string, string> = {
  get authenticated() {
    return m.settings_providers_signed_in();
  },
  get needs_login() {
    return m.settings_providers_needs_sign_in();
  },
  get missing_cli() {
    return m.settings_providers_app_not_installed();
  },
  get missing_credential() {
    return m.settings_providers_key_missing();
  },
  get none() {
    return m.settings_providers_no_sign_in_needed();
  },
  get unknown() {
    return m.settings_providers_not_verified();
  },
};

/** Plain label for a raw `auth_status.state` value; unknown values read as unavailable. */
export function providerAuthStateLabel(state: string): string {
  return AUTH_STATE_LABEL[state.trim()] ?? m.settings_providers_unavailable();
}
