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
export function providerVertexAuthLabel(auth: ProviderVertexAuth): string {
  return auth === "api_key" ? "API key (Express Mode)" : "ADC (gcloud / Service Account)";
}

/** Plain-language sign-in summary derived from both auth mode and real credential source. */
export function providerAuthSummary(provider: SettingsProviderEntry): string {
  if (isProviderVertexEnabled(provider.settings.vertex)) {
    return effectiveProviderVertexAuth(provider.settings.vertex) === "api_key"
      ? "Google Vertex AI (Express Mode API key)"
      : "Google Vertex AI (ADC)";
  }
  const mode = provider.auth_status?.mode?.trim() || provider.settings.auth_mode?.trim();
  if (mode === "bound_secret") {
    const secretRef = credentialReference(provider);
    if (secretRef.startsWith("env:")) {
      const envName = secretRef.slice("env:".length).trim();
      return envName ? `Uses ${envName} from the environment` : "Uses an environment variable";
    }
    if (secretRef.startsWith("vault:")) return "Key stored in Vault";
    return "Credential binding needs attention";
  }
  if (mode === "none" || provider.auth_status?.state === "none") return "No sign-in needed";
  if (mode === "native_cli" || !mode) {
    switch (provider.auth_status?.state) {
      case "authenticated":
        return "Signed in with the local CLI";
      case "needs_login":
        return "Sign in with the local CLI";
      case "unknown":
      case undefined:
        return "Local sign-in not verified";
      default:
        return "Local sign-in unavailable";
    }
  }
  return "Authentication mode not recognized";
}

export function providerStatusCopy(
  state: ProviderStateView,
  modelCount: number
): { label: string; tone: ProviderStateView["tone"] } {
  if (state.label === "installed" && modelCount > 0) {
    return { label: `Ready · ${modelCount} models`, tone: state.tone };
  }
  return { label: state.display, tone: state.tone };
}

const AUTH_STATE_LABEL: Record<string, string> = {
  authenticated: "Signed in",
  needs_login: "Needs sign-in",
  missing_cli: "App not installed",
  missing_credential: "Key missing",
  none: "No sign-in needed",
  unknown: "Not verified",
};

/** Plain label for a raw `auth_status.state` value; unknown values read as unavailable. */
export function providerAuthStateLabel(state: string): string {
  return AUTH_STATE_LABEL[state.trim()] ?? "Unavailable";
}
