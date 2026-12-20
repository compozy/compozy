import { useLocale } from "@compozy/i18n/react";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { type RuntimeCatalogProvider, useRuntimeModelCatalog } from "@/systems/model-catalog";
import { useProviders } from "@/systems/providers";
import type { RuntimeModelOption, RuntimeProviderOption } from "@/systems/runtime";
import { USER_SCOPE_SELECTOR, useWorkspace } from "@/systems/workspace";

import type { SessionDeriveScope } from "../adapters/session-derive-api";
import {
  continueProviderError,
  continueUserProviders,
  continueWorkspaceProviders,
} from "../lib/session-continue-providers";

export interface SessionContinueRuntimeOptions {
  providers: RuntimeProviderOption[];
  models: RuntimeModelOption[];
  loading: boolean;
  refreshing: boolean;
  refresh: () => void;
  catalogError: string | null;
  providerError?: string | null;
}

/**
 * Runtime-selector catalogs for the Continue dialog, scoped to the source's
 * workspace: the child is created there, so only its providers may be chosen.
 */
export function useSessionContinueRuntimeOptions(
  workspaceId: string,
  enabled: boolean,
  { computerId, profile }: SessionDeriveScope
): SessionContinueRuntimeOptions {
  const locale = useLocale();

  const remote = isRemoteComputerId(computerId);
  const userScope = workspaceId === "" || workspaceId === USER_SCOPE_SELECTOR;
  const workspace = useWorkspace(workspaceId, {
    enabled: enabled && !userScope,
    computerId,
    profile,
    includeProfileProviders: remote,
  });
  const inventory = useProviders({ enabled: enabled && userScope, computerId, profile });
  const providerSource = userScope ? inventory : workspace;
  const providers = userScope
    ? continueUserProviders(inventory.data?.providers)
    : continueWorkspaceProviders(workspace.data);
  const catalogProviders: RuntimeCatalogProvider[] = providers.map(provider => ({
    id: provider.id,
    needsAuth: provider.needs_auth,
  }));
  const catalog = useRuntimeModelCatalog(catalogProviders, {
    enabled: enabled && providers.length > 0,
    computerId,
    profile,
    workspaceId: remote && !userScope ? workspaceId : undefined,
  });
  return {
    providers,
    models: catalog.models,
    loading: providerSource.isLoading || catalog.loading,
    refreshing: catalog.refreshing,
    refresh: catalog.refresh,
    catalogError: catalog.error,
    providerError: continueProviderError(workspace.data, providerSource.error, locale),
  };
}
