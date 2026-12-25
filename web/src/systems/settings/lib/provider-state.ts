import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import type { PillTone } from "@compozy/ui";

import { isProviderEnabled } from "@/systems/providers";

import type { SettingsProviderEntry } from "../types";

export type ProviderStateLabel =
  | "disabled"
  | "installed"
  | "binary-missing"
  | "unconfigured"
  | "needs-sign-in"
  | "auth-unknown"
  | "auth-unavailable";

/** `check` runs the live sign-in check in place; the others open the editor. */
export type ProviderStateIntent = "edit" | "configure" | "check";

export interface ProviderStateView {
  tone: PillTone;
  label: ProviderStateLabel;
  display: string;
  hint: string | null;
  cta: { label: string; intent: ProviderStateIntent };
}

export function providerCredentialsConfigured(provider: SettingsProviderEntry): boolean {
  const credentials = provider.credentials ?? [];
  return credentials.every(credential => !credential.required || credential.present);
}

function authMode(provider: SettingsProviderEntry): string {
  return provider.auth_status?.mode?.trim() || provider.settings.auth_mode?.trim() || "native_cli";
}

export function deriveProviderStateLabel(provider: SettingsProviderEntry): ProviderStateLabel {
  // Turned off is a choice: it outranks install and sign-in facts, which stop mattering.
  if (!isProviderEnabled(provider.settings)) return "disabled";
  const authState = provider.auth_status?.state?.trim() || "unknown";
  if (!provider.command_available || authState === "missing_cli") return "binary-missing";
  if (!providerCredentialsConfigured(provider) || authState === "missing_credential") {
    return "unconfigured";
  }
  if (authState === "authenticated" && provider.auth_status?.unverified) return "auth-unknown";
  if (authMode(provider) === "none" || authState === "none" || authState === "authenticated") {
    return "installed";
  }
  if (authState === "needs_login") return "needs-sign-in";
  if (authState === "unknown") return "auth-unknown";
  return "auth-unavailable";
}

function firstMissingRequiredSlot(provider: SettingsProviderEntry): string | null {
  const missing = (provider.credentials ?? []).find(
    credential => credential.required && !credential.present
  );
  return missing?.target_env || missing?.name || null;
}

/**
 * A live check needs a status command or an ACP sign-in method; without either the daemon
 * cannot probe, so the action opens the editor where one can be configured.
 */
function signInCheckCta(
  provider: SettingsProviderEntry,
  locale: Locale = getLocale()
): ProviderStateView["cta"] {
  const checkable =
    Boolean(provider.settings.auth_status_command?.trim()) ||
    Boolean(provider.settings.auth_acp_method?.trim());
  return {
    label: m.settings_providers_check_sign_in({}, { locale }),
    intent: checkable ? "check" : "edit",
  };
}

export function getProviderStateView(
  provider: SettingsProviderEntry,
  locale: Locale = getLocale()
): ProviderStateView {
  const label = deriveProviderStateLabel(provider);
  switch (label) {
    case "disabled":
      return {
        tone: "neutral",
        label,
        display: m.settings_providers_disabled({}, { locale }),
        hint: null,
        cta: { label: m.settings_providers_edit_settings({}, { locale }), intent: "edit" },
      };
    case "installed":
      return {
        tone: "success",
        label,
        display: m.settings_providers_ready({}, { locale }),
        hint: null,
        cta: { label: m.settings_providers_edit_settings({}, { locale }), intent: "edit" },
      };
    case "unconfigured": {
      const slot = firstMissingRequiredSlot(provider);
      return {
        tone: "warning",
        label,
        display: m.settings_providers_needs_setup({}, { locale }),
        hint: slot
          ? m.settings_providers_add_a_value_for_slot_to_continue({ slot }, { locale })
          : m.settings_providers_a_required_key_is_missing({}, { locale }),
        cta: { label: m.settings_providers_add_key({}, { locale }), intent: "configure" },
      };
    }
    case "binary-missing": {
      const status = provider.auth_status;
      if (status?.state === "missing_cli" && status.login?.recommended_action === "inspect") {
        return {
          tone: "warning",
          label,
          display: m.settings_providers_command_unavailable({}, { locale }),
          hint:
            status.message?.trim() ||
            m.settings_providers_check_the_provider_command_in_settings({}, { locale }),
          cta: { label: m.settings_providers_edit_settings({}, { locale }), intent: "edit" },
        };
      }
      // Absence is a fact, not a warning: the amber stays for broken setups.
      return {
        tone: "neutral",
        label,
        display: m.settings_providers_not_installed({}, { locale }),
        hint: m.settings_providers_the_app_for_this_provider_isnt_installed_on({}, { locale }),
        cta: { label: m.settings_providers_edit_settings({}, { locale }), intent: "edit" },
      };
    }
    case "needs-sign-in":
      return {
        tone: "warning",
        label,
        display: m.settings_providers_needs_sign_in({}, { locale }),
        hint:
          provider.auth_status?.message?.trim() ||
          m.settings_providers_sign_in_before_starting_a_session({}, { locale }),
        cta: { label: m.settings_providers_sign_in_9({}, { locale }), intent: "configure" },
      };
    case "auth-unknown":
      if (provider.auth_status?.state === "authenticated" && provider.auth_status.unverified) {
        return {
          tone: "info",
          label,
          display: m.settings_providers_access_unverified({}, { locale }),
          hint: provider.auth_status.message?.trim() || null,
          cta: { label: m.settings_providers_edit_settings({}, { locale }), intent: "edit" },
        };
      }
      return {
        tone: "info",
        label,
        display: m.settings_providers_sign_in_unverified({}, { locale }),
        hint:
          provider.auth_status?.message?.trim() ||
          m.settings_providers_compozyos_couldnt_confirm_youre_signed_in({}, { locale }),
        cta: signInCheckCta(provider, locale),
      };
    case "auth-unavailable":
      return {
        tone: "destructive",
        label,
        display: m.settings_providers_sign_in_unavailable({}, { locale }),
        hint:
          provider.auth_status?.message?.trim() ||
          m.settings_providers_compozyos_couldnt_check_the_sign_in({}, { locale }),
        cta: signInCheckCta(provider, locale),
      };
  }
}

/** The summary shows the sign-in steps while the provider waits for a login it can describe. */
export function providerShowsLogin(
  provider: SettingsProviderEntry,
  locale: Locale = getLocale()
): boolean {
  return (
    getProviderStateView(provider, locale).label === "needs-sign-in" &&
    Boolean(provider.auth_status?.login)
  );
}
