import { keepPreviousData } from "@tanstack/react-query";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { SessionListFilters, SessionPayload } from "../types";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import type { LabeledCatalogGateStore } from "./session-labeled-catalog-gate";
import type { LabeledHeadAcceptanceTarget } from "./session-labeled-head-denial";
import type { SessionLabelBucket } from "./session-labels-types";
import type { SessionFacetsData } from "./session-list-multi-profile-merge";

export interface SessionCatalogPageView {
  sessions: SessionPayload[];
  total: number | undefined;
  labelBuckets?: SessionLabelBucket[];
  labelCatalogRevision?: string;
  /** The `instance_threads` mode the daemon applied; absent from a daemon that predates it. */
  instanceThreads?: "include" | "exclude" | "only";
  working: number | undefined;
  needsYou: number | undefined;
  loading: boolean;
  placeholder: boolean;
  loadingMore: boolean;
  failed: boolean;
  denied?: boolean;
  countUnavailable?: boolean;
  /** Present when a post-barrier head candidate awaits consumer validation (`#783`). */
  headAcceptanceTarget?: LabeledHeadAcceptanceTarget;
  /** Canonical QueryCache hash of the consumed head query for offline denial checks (`#824`). */
  headQueryHash?: string;
  loadMoreFailed: boolean;
  hasMore: boolean;
  paging: boolean;
  loadMore: () => void;
  retry: () => void;
}

export interface SessionCatalogResult extends SessionCatalogPageView {
  facets: SessionFacetsData["facets"] | undefined;
}

export const SESSION_CATALOG_NOOP = () => undefined;

export function unavailableCatalogPageView(
  overrides: Pick<SessionCatalogPageView, "loading" | "retry"> & {
    denied?: boolean;
    headQueryHash?: string;
  }
): SessionCatalogPageView {
  return {
    sessions: [],
    total: undefined,
    working: undefined,
    needsYou: undefined,
    loading: overrides.loading,
    placeholder: false,
    loadingMore: false,
    failed: true,
    ...(overrides.denied ? { denied: true } : {}),
    ...(overrides.headQueryHash ? { headQueryHash: overrides.headQueryHash } : {}),
    countUnavailable: true,
    loadMoreFailed: false,
    hasMore: false,
    paging: false,
    loadMore: SESSION_CATALOG_NOOP,
    retry: overrides.retry,
  };
}

export function unavailableCatalogResult(
  overrides: Pick<SessionCatalogResult, "loading" | "retry"> & {
    denied?: boolean;
    headQueryHash?: string;
  }
): SessionCatalogResult {
  return { ...unavailableCatalogPageView(overrides), facets: undefined };
}

export function scopedCatalogFilters(
  scope: DataScope | null,
  filters: SessionListFilters,
  lens: ProfileScopeParams,
  computerId: ComputerId | undefined,
  matchedWorkspaceIds: readonly string[] | null | undefined
): { scoped: SessionListFilters; emptyRemoteMatch: boolean } {
  if (isRemoteComputerId(computerId) && scope?.kind === "project" && matchedWorkspaceIds != null) {
    if (matchedWorkspaceIds.length === 0) {
      return {
        scoped: { ...filters, all_workspaces: true, ...lens },
        emptyRemoteMatch: true,
      };
    }
    return {
      scoped: {
        ...filters,
        all_workspaces: true,
        workspace_ids: [...matchedWorkspaceIds],
        ...lens,
      },
      emptyRemoteMatch: false,
    };
  }
  return {
    scoped: sessionCatalogScopedFilters(scope, filters, lens),
    emptyRemoteMatch: false,
  };
}

/**
 * `#859-(1)`: Builds a `placeholderData` callback whose identity changes whenever `resetToken`
 * advances on a profile head-403 reset, busting TanStack `QueryObserver`'s memoized placeholder
 * cache so pre-reset search rows vanish immediately before a pending search response arrives.
 */
export function createSessionCatalogPlaceholderData(input: {
  disabled: boolean;
  computerId: ComputerId;
  profileId: string | undefined;
  populationKey: string;
  resetToken: number;
  gateStore: LabeledCatalogGateStore | null;
}) {
  const { disabled, computerId, profileId, populationKey, resetToken, gateStore } = input;
  return <TData>(
    previousData: TData | undefined,
    previousQuery:
      | {
          queryKey: readonly unknown[];
          queryHash: string;
          state: { dataUpdatedAt: number };
        }
      | undefined
  ): TData | undefined => {
    if (disabled || previousData === undefined) return undefined;
    if (previousQuery?.queryKey[1] !== computerId) return undefined;
    if (
      resetToken > 0 &&
      gateStore &&
      !gateStore.isOfflinePageAllowedAfterDenial(
        computerId,
        profileId,
        previousQuery.queryHash,
        previousQuery.state.dataUpdatedAt
      )
    ) {
      return undefined;
    }
    const previousFilters = previousQuery.queryKey[6];
    if (!previousFilters || typeof previousFilters !== "object") return undefined;
    const { q: _previousSearch, ...previousPopulation } = previousFilters as SessionListFilters;
    return JSON.stringify(previousPopulation) === populationKey
      ? keepPreviousData(previousData)
      : undefined;
  };
}
