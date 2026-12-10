import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { queryOptions, type QueryClient } from "@tanstack/react-query";

import {
  ModelCatalogApiError,
  getProviderModelStatus,
  getModelSourceStatus,
  listAllModels,
  listProviderModels,
  refreshAllModels,
} from "../adapters/model-catalog-api";
import type { AllModelsQuery, ModelCatalogScope, ProviderModelsQuery } from "../types";
import { modelCatalogKeys } from "./query-keys";

const STALE_TIME = 30_000;
const REFETCH_INTERVAL = 60_000;
const RETRY_LIMIT = 2;

function shouldRetry(failureCount: number, error: Error): boolean {
  if (error instanceof ModelCatalogApiError && error.status === 403) {
    return false;
  }
  return failureCount < RETRY_LIMIT;
}

export interface ProviderModelsListOptionsArgs extends ProviderModelsQuery {
  enabled?: boolean;
}

export function providerModelsListOptions(args: ProviderModelsListOptionsArgs) {
  const providerId = args.providerId.trim();
  return queryOptions({
    queryKey: modelCatalogKeys.providerModels(
      providerId,
      args.sourceId,
      args.includeStale,
      args.view
    ),
    queryFn: ({ signal }) =>
      listProviderModels(
        { providerId, sourceId: args.sourceId, includeStale: args.includeStale, view: args.view },
        signal
      ),
    enabled: providerId.length > 0 && (args.enabled ?? true),
    staleTime: STALE_TIME,
    refetchInterval: REFETCH_INTERVAL,
    retry: shouldRetry,
  });
}

export interface AllModelsListOptionsArgs extends Omit<AllModelsQuery, "refresh"> {
  computerId?: ComputerId;
  enabled?: boolean;
}

export function initialModelCatalogReadinessOptions(
  queryClient: QueryClient,
  enabled: boolean,
  computerId?: ComputerId,
  scope?: ModelCatalogScope
) {
  return queryOptions({
    queryKey: modelCatalogKeys.forComputer(computerId, scope?.profile, scope?.workspaceId)
      .initialReadiness,
    queryFn: async ({ signal }) => {
      const input = scope ?? {};
      try {
        if (isRemoteComputerId(computerId)) await refreshAllModels(input, signal, computerId);
        else await refreshAllModels(input, signal);
      } finally {
        await queryClient.invalidateQueries({
          queryKey: modelCatalogKeys.forComputer(computerId).all,
        });
      }
      return true;
    },
    enabled,
    staleTime: Number.POSITIVE_INFINITY,
    gcTime: Number.POSITIVE_INFINITY,
    retry: false,
    refetchOnMount: false,
    refetchOnReconnect: false,
    refetchOnWindowFocus: false,
  });
}

export function allModelsListOptions(args: AllModelsListOptionsArgs = {}) {
  const providerId = args.providerId?.trim();
  return queryOptions({
    queryKey: modelCatalogKeys
      .forComputer(args.computerId, args.profile, args.workspaceId)
      .allModels(args.view, providerId, args.sourceId, args.includeStale),
    queryFn: ({ signal }) =>
      listAllModels(
        {
          providerId,
          sourceId: args.sourceId,
          includeStale: args.includeStale,
          view: args.view,
          ...(args.profile ? { profile: args.profile } : {}),
          ...(args.workspaceId ? { workspaceId: args.workspaceId } : {}),
        },
        signal,
        args.computerId
      ),
    enabled: args.enabled ?? true,
    staleTime: STALE_TIME,
    refetchInterval: REFETCH_INTERVAL,
    retry: shouldRetry,
  });
}

export interface ProviderModelStatusOptionsArgs {
  providerId: string;
  enabled?: boolean;
}

export function providerModelStatusOptions(args: ProviderModelStatusOptionsArgs) {
  const providerId = args.providerId.trim();
  return queryOptions({
    queryKey: modelCatalogKeys.providerStatus(providerId),
    queryFn: ({ signal }) => getProviderModelStatus(providerId, signal),
    enabled: providerId.length > 0 && (args.enabled ?? true),
    staleTime: STALE_TIME,
    refetchInterval: REFETCH_INTERVAL,
    retry: shouldRetry,
  });
}

export function modelSourceStatusOptions(
  enabled = true,
  computerId?: ComputerId,
  scope?: ModelCatalogScope
) {
  return queryOptions({
    queryKey: modelCatalogKeys.forComputer(computerId, scope?.profile, scope?.workspaceId)
      .sourceStatus,
    queryFn: ({ signal }) =>
      scope
        ? getModelSourceStatus(signal, computerId, scope)
        : getModelSourceStatus(signal, computerId),
    enabled,
    staleTime: STALE_TIME,
    refetchInterval: REFETCH_INTERVAL,
    retry: shouldRetry,
  });
}
