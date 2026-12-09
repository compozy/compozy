import { isRemoteComputerId } from "@/lib/computer-scope";
import {
  providerNeedsAuth,
  type RuntimeCatalogProvider,
  useRuntimeModelCatalog,
} from "@/systems/model-catalog";
import { isProviderEnabled, useProviders } from "@/systems/providers";
import type { RuntimeModelOption, RuntimeProviderOption } from "@/systems/runtime";
import { USER_SCOPE_SELECTOR, useWorkspace, workspaceProviderToOption } from "@/systems/workspace";

import type { SessionDeriveScope } from "../adapters/session-derive-api";

export interface SessionContinueRuntimeOptions {
  providers: RuntimeProviderOption[];
  models: RuntimeModelOption[];
  loading: boolean;
  refreshing: boolean;
  refresh: () => void;
  catalogError: string | null;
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
  const remote = isRemoteComputerId(computerId);
  const remoteUser = remote && (workspaceId === "" || workspaceId === USER_SCOPE_SELECTOR);
  const workspace = useWorkspace(workspaceId, {
    enabled: enabled && !remoteUser && workspaceId !== "",
    computerId,
    profile,
    includeProfileProviders: remote,
  });
  const inventory = useProviders({ enabled: enabled && remoteUser, computerId, profile });
  const providers: RuntimeProviderOption[] = remoteUser
    ? (inventory.data?.providers ?? []).filter(isProviderEnabled).map(provider => ({
        id: provider.name,
        name: provider.display_name?.trim() || provider.name,
        runtime_strategy: provider.runtime_strategy,
        needs_auth: providerNeedsAuth(provider.auth_status?.state),
      }))
    : (workspace.data?.profile_providers ?? workspace.data?.providers ?? []).map(
        workspaceProviderToOption
      );
  const catalogProviders: RuntimeCatalogProvider[] = providers.map(provider => ({
    id: provider.id,
    needsAuth: provider.needs_auth,
  }));
  const catalog = useRuntimeModelCatalog(catalogProviders, {
    enabled: enabled && providers.length > 0,
    computerId,
    profile,
    workspaceId: remote && !remoteUser ? workspaceId : undefined,
  });
  return {
    providers,
    models: catalog.models,
    loading: (remoteUser ? inventory.isLoading : workspace.isLoading) || catalog.loading,
    refreshing: catalog.refreshing,
    refresh: catalog.refresh,
    catalogError:
      (remote ? (remoteUser ? inventory.error?.message : workspace.error?.message) : null) ??
      catalog.error,
  };
}
