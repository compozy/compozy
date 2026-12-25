import { useWindowQuery } from "@/hooks/use-window-query";
import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_core";
import type { ComputerId } from "@/lib/computer-scope";
import { useMemo } from "react";

import { ModelCatalogApiError } from "../adapters/model-catalog-api";
import { modelSourceFailureMessage, modelRefreshErrorMessage } from "../lib/model-source-failure";
import { allModelsListOptions, modelSourceStatusOptions } from "../lib/query-options";
import { toRuntimeModelOptions } from "../lib/to-runtime-selector-options";
import type { ModelCatalogScope, ProviderModelPayload, ProviderModelSourceStatus } from "../types";
import { useInitialModelCatalogRefresh } from "./use-initial-model-catalog-refresh";
import { useRefreshAllModels } from "./use-refresh-all-models";
import type { RuntimeModelOption } from "@/systems/runtime";

export interface RuntimeCatalogProvider {
  id: string;
  /** When the provider needs sign-in every one of its model rows is disabled. */
  needsAuth?: boolean;
}

export interface RuntimeModelCatalog {
  /**
   * Cross-provider `view=all` models mapped for the selector, restricted to the
   * providers the surface allows. Curated browsing applies to All models; a
   * provider chip browses that provider's full catalog, like search.
   */
  models: RuntimeModelOption[];
  /** Raw daemon payloads keyed by provider id (reasoning-source derivation). */
  payloadsByProvider: Record<string, ProviderModelPayload[]>;
  loading: boolean;
  /** The aggregate query has RESOLVED at least once (distinct from `!loading`). */
  loaded: boolean;
  error: string | null;
  /** Any allowed row is serving a stale source projection. */
  stale: boolean;
  /** Refresh the whole catalog (truthful global refresh for All/Favorites surfaces). */
  refresh: () => void;
  refreshing: boolean;
  refreshError: string | null;
  providerIssues: Record<string, string>;
}

function describeCatalogError(error: unknown, locale: Locale = getLocale()): string {
  if (error instanceof Error && error.message.trim().length > 0) return error.message;
  return m.web_core_failed_to_load_provider_models({}, { locale });
}

/**
 * Load the cross-provider catalog with a SINGLE aggregate `view=all` request
 * (`GET /api/model-catalog/models`) rather than fanning out per provider. Rows
 * are filtered down to the providers a surface allows — a workspace agent or
 * session flow can therefore never select a provider outside its workspace
 * provider set — and each row is disabled when its provider needs sign-in.
 * Curated browsing applies to All models; a provider chip or search reaches the
 * full set; both span every allowed provider per `_spec.md` §6.1 behavior rule 4. Refresh targets the
 * aggregate refresh endpoint so the visible affordance truthfully refreshes the
 * whole catalog instead of a single provider.
 */
export function useRuntimeModelCatalog(
  providers: readonly RuntimeCatalogProvider[],
  options: ModelCatalogScope & {
    enabled?: boolean;
    includeStale?: boolean;
    computerId?: ComputerId;
  } = {}
): RuntimeModelCatalog {
  const locale = useLocale();

  const { enabled = true, includeStale = true, computerId, profile, workspaceId } = options;
  const scope = profile || workspaceId ? { profile, workspaceId } : undefined;
  const query = useWindowQuery(
    allModelsListOptions({ view: "all", includeStale, enabled, computerId, ...scope })
  );
  const refreshMutation = useRefreshAllModels(computerId, scope);
  const { mutate: refreshAllModels } = refreshMutation;
  const sourceStatus = useWindowQuery(modelSourceStatusOptions(enabled, computerId, scope));

  // Without explicit memoization, React Compiler rebuilds these Map/array
  // projections on unrelated shell renders and wakes their consumers.
  const payloads = query.data?.models;
  const projection = useMemo(
    () => projectRuntimeModels(providers, payloads, locale),
    [providers, payloads, locale]
  );
  const missingAllowedProvider = query.isSuccess && projection.missingAllowedProvider;
  const initialRefresh = useInitialModelCatalogRefresh({
    enabled,
    missingAllowedProvider,
    computerId,
    scope,
  });

  // A user-initiated refresh must re-run discovery: an unforced refresh is a no-op
  // while the daemon's cached source status (even a failed one) is within its TTL.
  const refresh = () => refreshAllModels({ force: true });

  const refreshFailure = refreshMutation.isIdle
    ? missingAllowedProvider
      ? initialRefresh.error
      : null
    : refreshMutation.error;
  const failureSources =
    refreshFailure instanceof ModelCatalogApiError ? refreshFailure.sources : [];
  const failureIsCurrent =
    refreshFailure instanceof ModelCatalogApiError &&
    refreshFailure.observedAt >= sourceStatus.dataUpdatedAt;
  const sources =
    sourceStatus.isError && failureIsCurrent && failureSources.length > 0
      ? failureSources
      : (sourceStatus.data?.sources ?? refreshMutation.data?.sources ?? failureSources);
  const { displayedSources, providerIssues } = useMemo(
    () => projectProviderIssues(projection.allowed, projection.payloadsByProvider, sources, locale),
    [projection, sources, locale]
  );

  return {
    models: projection.models,
    payloadsByProvider: projection.payloadsByProvider,
    loading: query.isLoading,
    loaded: query.isSuccess,
    error: query.error ? describeCatalogError(query.error, locale) : null,
    stale: projection.stale,
    refresh,
    refreshing: refreshMutation.isPending || initialRefresh.isFetching,
    providerIssues,
    refreshError: modelRefreshErrorMessage(refreshFailure, displayedSources, locale),
  };
}

function projectRuntimeModels(
  providers: readonly RuntimeCatalogProvider[],
  payloads: readonly ProviderModelPayload[] | undefined,
  locale: Locale = getLocale()
) {
  // Ordered allow-list: preserves the surface's provider order and carries each
  // provider's auth state so rows for a signed-out provider render disabled.
  const allowed = new Map<string, boolean>();
  for (const provider of providers) {
    const id = provider.id.trim();
    if (id.length > 0 && !allowed.has(id)) allowed.set(id, Boolean(provider.needsAuth));
  }

  const payloadsByProvider: Record<string, ProviderModelPayload[]> = {};
  for (const model of payloads ?? []) {
    if (!allowed.has(model.provider_id)) continue;
    const providerPayloads = payloadsByProvider[model.provider_id] ?? [];
    providerPayloads.push(model);
    payloadsByProvider[model.provider_id] = providerPayloads;
  }

  const models: RuntimeModelOption[] = [];
  for (const [providerId, needsAuth] of allowed) {
    const bucket = payloadsByProvider[providerId];
    if (!bucket) continue;
    models.push(...toRuntimeModelOptions(bucket, { providerNeedsAuth: needsAuth }, locale));
  }

  const stale = Object.values(payloadsByProvider).some(bucket => bucket.some(model => model.stale));
  const missingAllowedProvider = [...allowed].some(
    ([providerId, needsAuth]) => !needsAuth && payloadsByProvider[providerId] === undefined
  );
  return { allowed, payloadsByProvider, models, stale, missingAllowedProvider };
}

function projectProviderIssues(
  allowed: ReadonlyMap<string, boolean>,
  payloadsByProvider: Readonly<Record<string, ProviderModelPayload[]>>,
  sources: readonly ProviderModelSourceStatus[],
  locale: Locale = getLocale()
) {
  const providerIssues: Record<string, string> = {};
  const displayedSources = sources.filter(source => allowed.has(source.provider_id));
  for (const source of displayedSources) {
    const message = modelSourceFailureMessage(source, locale);
    if (
      message &&
      (!providerIssues[source.provider_id] || source.failure_reason === "auth_required")
    ) {
      providerIssues[source.provider_id] = message;
    }
  }

  for (const [providerId, bucket] of Object.entries(payloadsByProvider)) {
    if (allowed.get(providerId)) continue;
    const unconfirmed = bucket.find(
      model =>
        model.available === false && model.last_error?.startsWith("live catalog unavailable:")
    );
    if (
      unconfirmed?.last_error &&
      !displayedSources.some(
        source => source.provider_id === providerId && source.failure_reason === "auth_required"
      )
    ) {
      providerIssues[providerId] = unconfirmed.last_error;
    }
  }

  return { displayedSources, providerIssues };
}
