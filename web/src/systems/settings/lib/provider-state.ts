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
function signInCheckCta(provider: SettingsProviderEntry): ProviderStateView["cta"] {
  const checkable =
    Boolean(provider.settings.auth_status_command?.trim()) ||
    Boolean(provider.settings.auth_acp_method?.trim());
  return { label: "Check sign-in", intent: checkable ? "check" : "edit" };
}

export function getProviderStateView(provider: SettingsProviderEntry): ProviderStateView {
  const label = deriveProviderStateLabel(provider);
  switch (label) {
    case "disabled":
      return {
        tone: "neutral",
        label,
        display: "Disabled",
        hint: null,
        cta: { label: "Edit settings", intent: "edit" },
      };
    case "installed":
      return {
        tone: "success",
        label,
        display: "Ready",
        hint: null,
        cta: { label: "Edit settings", intent: "edit" },
      };
    case "unconfigured": {
      const slot = firstMissingRequiredSlot(provider);
      return {
        tone: "warning",
        label,
        display: "Needs setup",
        hint: slot ? `Add a value for ${slot} to continue.` : "A required key is missing.",
        cta: { label: "Add key", intent: "configure" },
      };
    }
    case "binary-missing": {
      const status = provider.auth_status;
      if (status?.state === "missing_cli" && status.login?.recommended_action === "inspect") {
        return {
          tone: "warning",
          label,
          display: "Command unavailable",
          hint: status.message?.trim() || "Check the provider command in settings.",
          cta: { label: "Edit settings", intent: "edit" },
        };
      }
      // Absence is a fact, not a warning: the amber stays for broken setups.
      return {
        tone: "neutral",
        label,
        display: "Not installed",
        hint: "The app for this provider isn't installed on this computer yet.",
        cta: { label: "Edit settings", intent: "edit" },
      };
    }
    case "needs-sign-in":
      return {
        tone: "warning",
        label,
        display: "Needs sign-in",
        hint: provider.auth_status?.message?.trim() || "Sign in before starting a session.",
        cta: { label: "Sign in", intent: "configure" },
      };
    case "auth-unknown":
      return {
        tone: "info",
        label,
        display: "Sign-in unverified",
        hint:
          provider.auth_status?.message?.trim() || "CompozyOS couldn't confirm you're signed in.",
        cta: signInCheckCta(provider),
      };
    case "auth-unavailable":
      return {
        tone: "destructive",
        label,
        display: "Sign-in unavailable",
        hint: provider.auth_status?.message?.trim() || "CompozyOS couldn't check the sign-in.",
        cta: signInCheckCta(provider),
      };
  }
}

/** The summary shows the sign-in steps while the provider waits for a login it can describe. */
export function providerShowsLogin(provider: SettingsProviderEntry): boolean {
  return (
    getProviderStateView(provider).label === "needs-sign-in" && Boolean(provider.auth_status?.login)
  );
}
