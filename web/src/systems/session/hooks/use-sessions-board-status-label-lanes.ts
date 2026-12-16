import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext } from "react";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "./use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import {
  resolveBoardLabelActiveSources,
  resolveBoardLabelFacet,
} from "../lib/session-board-label-owners";
import {
  boardSourceStatusSummary,
  isBoardForbiddenError,
  scopeLabelBoardFilters,
} from "../lib/session-board-label-query";
import {
  buildBoardStatusLabelLanes,
  buildBoardStatusLaneSources,
  statusLaneGroupTitle,
  type BoardStatusLabelLane,
} from "../lib/session-board-status-label-lanes";
import { SESSION_BOARD_COLUMNS } from "../lib/session-board-contract";
import {
  expectedActiveGroupLabelIds,
  isValidSessionCatalogPageLabelContract,
} from "../lib/session-catalog-label-contract";
import { sessionKeys } from "../lib/query-keys";
import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import { findFacetByGroupRef, sourceCatalogKey } from "../lib/session-labels-model";
import { compileLabelReadForSource } from "../lib/session-labels-query-model";
import type {
  SessionLabelBucket,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../lib/session-labels-types";
import type { SessionRowComputerInfo } from "../lib/session-list-computer";
import { buildOfflineGroupedLabelBuckets } from "../lib/session-list-label-buckets";
import { readCachedOfflineLabelMatchesForComputer } from "../lib/session-offline-catalog";
import type { SessionListFilters } from "../types";

export interface UseSessionsBoardStatusLabelLanesInput {
  scope: DataScope | null;
  lens: ProfileScopeParams;
  computerId?: ComputerId;
  bandComputerId?: ComputerId;
  bandSource?: ComputerSessionsSource;
  together?: boolean;
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
  baseFilters: SessionListFilters;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  writableComputers?: ReadonlySet<ComputerId>;
  computerBySessionId?: ReadonlyMap<string, SessionRowComputerInfo>;
  offline?: boolean;
}

export interface SessionsBoardStatusLabelLanesModel {
  groupRef: SessionLabelViewState["groupBy"];
  groupTitle: string;
  groupNameKey: string;
  facet: ReturnType<typeof resolveBoardLabelFacet>;
  lanes: BoardStatusLabelLane[];
  laneSources: ComputerSessionsSource[];
  /** Label sources restricted to settled healthy discovery heads (excludes loading/failed/denied). */
  laneLabelSources: SessionLabelSourcesModel;
  loading: boolean;
  sourceStatus: ReturnType<typeof boardSourceStatusSummary>;
  headFailedSources: SessionLabelSourceCatalog[];
  headDeniedSources: SessionLabelSourceCatalog[];
  retryFailedHeads: () => void;
  offline: boolean;
  multiSource: boolean;
}

/**
 * Discovers authoritative Kanban Status label swimlanes (`_uiux.md` §F, `#238`) across the
 * effective computer & profile scope via `limit=1` `label_view: "rows"` head reads per source
 * (never grouping only a loaded page), validating every grouped head against its source catalog.
 */
export function useSessionsBoardStatusLabelLanes({
  scope,
  lens,
  computerId = LOCAL_COMPUTER_ID,
  bandComputerId,
  bandSource,
  together = false,
  labelView,
  labelSources,
  baseFilters,
  matchedWorkspaceIdsByComputer,
  writableComputers,
  computerBySessionId,
  offline = false,
}: UseSessionsBoardStatusLabelLanesInput): SessionsBoardStatusLabelLanesModel {
  const queryClient = useContext(QueryClientContext);
  const groupRef = labelView.groupBy;
  const normalizedComputer = normalizeComputerId(computerId);
  const activeSources = resolveBoardLabelActiveSources({
    sources: labelSources.sources,
    computerId: normalizedComputer,
    lens,
    together,
  });
  const sourceCatalog = activeSources.length === 1 ? activeSources[0] : undefined;
  const sk = sourceCatalog ? sourceCatalogKey(normalizedComputer, sourceCatalog.profileId) : "";
  const sharedFacet = groupRef ? findFacetByGroupRef(labelSources.facets, groupRef) : undefined;
  const facet = resolveBoardLabelFacet({
    groupRef,
    facets: labelSources.facets,
    together,
    bandComputerId,
    sourceCatalog,
    activeSources,
    sk,
  });
  const sourceStatus = boardSourceStatusSummary(activeSources);
  const isOffline =
    offline || (activeSources.length > 0 && activeSources.every(src => src.status === "offline"));
  const multiSource = activeSources.length > 1;

  const headView: SessionLabelViewState = {
    ...labelView,
    columnGroup: null,
  };
  const headSpecs =
    !groupRef || isOffline
      ? []
      : activeSources.map(src => {
          const compiled = compileLabelReadForSource({
            view: headView,
            facets: labelSources.facets,
            source: src,
            mode: "list",
            useCommonSortOrder: false,
          });
          const scoped = scopeLabelBoardFilters({
            source: src,
            scope,
            matchedWorkspaceIdsByComputer,
            baseFilters,
            compiled,
            extra: {
              limit: 1,
              label_view: "rows",
              ...(compiled.missingGroupingAxis ? { skip_total: false } : {}),
            },
          });
          return {
            src,
            sk: sourceCatalogKey(src.computerId, src.profileId),
            compiled,
            emptyRemoteMatch: scoped.emptyRemoteMatch,
            filters: scoped.filters,
            enabled:
              src.status === "ok" &&
              !compiled.blockedByCatalog &&
              !compiled.impossible &&
              !scoped.emptyRemoteMatch &&
              scope !== null,
          };
        });

  const headQueries = useQueries({
    queries: headSpecs.map(spec => ({
      ...sessionCatalogPageQueryOptions(spec.filters, undefined, spec.src.computerId),
      enabled: spec.enabled,
    })),
  });

  const sourceBuckets = new Map<string, readonly SessionLabelBucket[]>();
  const missingAxisTotals = new Map<string, number>();
  const healthySourceKeys = new Set<string>();
  const headFailedSources: SessionLabelSourceCatalog[] = [];
  const headDeniedSources: SessionLabelSourceCatalog[] = [];
  const retryableHeadIndices: number[] = [];
  let anyHeadLoading = false;
  let settledHealthyHeads = 0;

  headSpecs.forEach((spec, index) => {
    if (spec.emptyRemoteMatch || spec.compiled.impossible) {
      settledHealthyHeads += 1;
      healthySourceKeys.add(spec.sk);
      if (spec.compiled.missingGroupingAxis) missingAxisTotals.set(spec.sk, 0);
      else sourceBuckets.set(spec.sk, []);
      return;
    }
    if (!spec.enabled) return;
    const query = headQueries[index];
    if (!query || query.isLoading) {
      anyHeadLoading = true;
      return;
    }
    if (query.isError) {
      if (isBoardForbiddenError(query.error)) {
        headDeniedSources.push(spec.src);
      } else {
        headFailedSources.push(spec.src);
        retryableHeadIndices.push(index);
      }
      return;
    }
    if (!query.data) {
      headFailedSources.push(spec.src);
      retryableHeadIndices.push(index);
      return;
    }
    const bucketValidation =
      !spec.compiled.missingGroupingAxis && spec.compiled.sourceGroupId
        ? {
            expectedActiveLabelIds: expectedActiveGroupLabelIds(
              spec.src,
              spec.compiled.sourceGroupId
            ),
          }
        : undefined;
    const validContract = isValidSessionCatalogPageLabelContract(
      spec.filters,
      query.data,
      bucketValidation
    );
    const validMissingTotal =
      !spec.compiled.missingGroupingAxis ||
      (typeof query.data.page.total === "number" &&
        Number.isSafeInteger(query.data.page.total) &&
        query.data.page.total >= 0);
    if (!validContract || !validMissingTotal) {
      headFailedSources.push(spec.src);
      retryableHeadIndices.push(index);
      return;
    }
    settledHealthyHeads += 1;
    healthySourceKeys.add(spec.sk);
    if (spec.compiled.missingGroupingAxis) {
      missingAxisTotals.set(spec.sk, query.data.page.total!);
    } else if (query.data.label_buckets !== undefined) {
      sourceBuckets.set(spec.sk, query.data.label_buckets);
    }
  });

  const offlineBuckets =
    groupRef && isOffline
      ? buildOfflineGroupedLabelBuckets({
          computerFacet: facet,
          fallbackFacet: sharedFacet,
          groupRef,
          byProfile: [
            ...new Set(activeSources.map(s => normalizeComputerId(s.computerId))),
          ].flatMap(cid => {
            const filterVariants: SessionListFilters[] = [
              baseFilters,
              ...SESSION_BOARD_COLUMNS.map(col => ({
                ...baseFilters,
                board_column: [col.id],
              })),
            ];
            return filterVariants.flatMap(
              variantFilters =>
                readCachedOfflineLabelMatchesForComputer({
                  queryClient,
                  computerId: cid,
                  scope,
                  matchedWorkspaceIds: matchedWorkspaceIdsByComputer?.get(cid),
                  baseFilters: variantFilters,
                  labelView: headView,
                  labelSources,
                  mode: "list",
                }).byProfile
            );
          }),
        })
      : undefined;

  const eligibleActiveSources = isOffline
    ? activeSources
    : activeSources.filter(src => {
        const sourceKey = sourceCatalogKey(src.computerId, src.profileId);
        return src.status === "ok" && healthySourceKeys.has(sourceKey);
      });

  const laneLabelSources: SessionLabelSourcesModel = isOffline
    ? labelSources
    : {
        ...labelSources,
        sources: eligibleActiveSources,
        bySourceKey: new Map(
          eligibleActiveSources.map(src => [sourceCatalogKey(src.computerId, src.profileId), src])
        ),
      };

  const lanes = groupRef
    ? buildBoardStatusLabelLanes({
        groupRef,
        facet,
        sharedFacet,
        activeSources: eligibleActiveSources,
        sourceBuckets,
        missingAxisTotals,
        multiSource,
        offlineBuckets,
      })
    : [];

  const laneSources = buildBoardStatusLaneSources({
    activeSources: eligibleActiveSources,
    bandSource,
    matchedWorkspaceIdsByComputer,
    writableComputers,
    computerBySessionId,
  });

  const hasLoadingCatalog =
    labelSources.isLoading || activeSources.some(src => src.status === "loading");
  const loading =
    !isOffline &&
    settledHealthyHeads === 0 &&
    headFailedSources.length === 0 &&
    headDeniedSources.length === 0 &&
    (anyHeadLoading || hasLoadingCatalog);

  const retryFailedHeads = () => {
    for (const src of sourceStatus.errorSources) {
      void queryClient?.invalidateQueries({
        queryKey: sessionKeys.forComputer(src.computerId).labelCatalogForProfile(src.profileId),
      });
    }
    for (const index of retryableHeadIndices) {
      void headQueries[index]?.refetch();
    }
  };

  const groupTitle = groupRef ? statusLaneGroupTitle(facet, sharedFacet, groupRef) : "label";
  const groupNameKey =
    facet?.group?.name_key ??
    sharedFacet?.group?.name_key ??
    groupRef?.fallbackGroupNameKey ??
    "missing";

  return {
    groupRef,
    groupTitle,
    groupNameKey,
    facet,
    lanes,
    laneSources,
    laneLabelSources,
    loading,
    sourceStatus,
    headFailedSources,
    headDeniedSources,
    retryFailedHeads,
    offline: isOffline,
    multiSource,
  };
}
