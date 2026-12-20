import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
import { providerNeedsAuth } from "@/systems/model-catalog";
import { isProviderEnabled, type ProviderSummary } from "@/systems/providers";
import type { RuntimeProviderOption } from "@/systems/runtime";
import { workspaceProviderToOption, type WorkspaceDetailPayload } from "@/systems/workspace";

export function continueUserProviders(
  inventory: readonly ProviderSummary[] = []
): RuntimeProviderOption[] {
  const providers: RuntimeProviderOption[] = [];
  for (const provider of inventory) {
    if (!isProviderEnabled(provider)) continue;
    providers.push({
      id: provider.name,
      name: provider.display_name?.trim() || provider.name,
      runtime_strategy: provider.runtime_strategy,
      needs_auth: providerNeedsAuth(provider.auth_status?.state),
    });
  }
  return providers;
}

export function continueWorkspaceProviders(
  workspace: WorkspaceDetailPayload | undefined
): RuntimeProviderOption[] {
  if (workspace?.profile_providers_unavailable === true) return [];
  return (workspace?.profile_providers ?? workspace?.providers ?? []).map(
    workspaceProviderToOption
  );
}

export function continueProviderError(
  workspace: WorkspaceDetailPayload | undefined,
  error: Error | null,
  locale: Locale = getLocale()
): string | null {
  if (workspace?.profile_providers_unavailable === true)
    return m.session_management_couldnt_load_providers_for_this_profile({}, { locale });
  return error?.message ?? null;
}
