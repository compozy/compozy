import { type Locale, getLocale } from "@compozy/i18n";
import type { QueryClient } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type {
  SessionsBoardStatusLabelLanesModel,
  StatusLabelLaneNoticeModel,
} from "../hooks/use-sessions-board-status-label-lanes";
import { sessionKeys } from "./query-keys";
import { SESSION_BOARD_COLUMNS } from "./session-board-contract";
import {
  resolveBoardLabelActiveSources,
  resolveBoardLabelFacet,
} from "./session-board-label-owners";
import { boardSourceStatusSummary, scopeLabelBoardFilters } from "./session-board-label-query";
import {
  buildBoardStatusLabelLanes,
  buildBoardStatusLaneSources,
  formatStatusLaneSourceName,
  resolveBoardStatusLaneOwnerSources,
  statusLaneGroupTitle,
} from "./session-board-status-label-lanes";
import type { LabeledCatalogGateStore } from "./session-labeled-catalog-gate";
import { findFacetByGroupRef, sourceCatalogKey } from "./session-labels-model";
import {
  compileLabelReadForSource,
  type CompiledSourceLabelRead,
} from "./session-labels-query-model";
import type {
  SessionLabelBucket,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "./session-labels-types";
import type { SessionRowComputerInfo } from "./session-list-computer";
import { buildOfflineGroupedLabelBuckets } from "./session-list-label-buckets";
import { readCachedOfflineLabelMatchesForComputer } from "./session-offline-catalog";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";

export interface BoardStatusLaneHeadSpec {
  src: SessionLabelSourceCatalog;
  sk: string;
  compiled: CompiledSourceLabelRead;
  emptyRemoteMatch: boolean;
  filters: SessionListFilters;
  enabled: boolean;
}

export interface BoardStatusLaneHeadQueryResult {
  data: SessionCatalogPageResponse | undefined;
  isLoading: boolean;
  isError: boolean;
  error: unknown;
  refetch: () => Promise<unknown>;
}

export function buildBoardStatusLaneHeadPlan(
  input: {
    scope: DataScope | null;
    lens: ProfileScopeParams;
    computerId: ComputerId;
    bandComputerId?: ComputerId;
    together: boolean;
    labelView: SessionLabelViewState;
    labelSources: SessionLabelSourcesModel;
    baseFilters: SessionListFilters;
    matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
    offline: boolean;
    gateStore: LabeledCatalogGateStore | null;
  },
  locale: Locale = getLocale()
) {
  const {
    scope,
    lens,
    computerId,
    bandComputerId,
    together,
    labelView,
    labelSources,
    baseFilters,
    matchedWorkspaceIdsByComputer,
    offline,
    gateStore,
  } = input;
  const groupRef = labelView.groupBy;
  const isHeadDenied = (cid: ComputerId, profileId: string) =>
    Boolean(gateStore?.isHeadDenied(cid, profileId));
  const normalizedComputer = normalizeComputerId(computerId);
  const ownerSources = resolveBoardStatusLaneOwnerSources({
    sources: labelSources.sources,
    computerId: normalizedComputer,
    lens,
    together,
  });
  const activeSources = resolveBoardLabelActiveSources({
    sources: labelSources.sources,
    computerId: normalizedComputer,
    lens,
    together,
  });
  const sourceCatalog = activeSources.length === 1 ? activeSources[0] : undefined;
  const sk = sourceCatalog ? sourceCatalogKey(normalizedComputer, sourceCatalog.profileId) : "";
  const sharedFacet = groupRef ? findFacetByGroupRef(labelSources.facets, groupRef) : undefined;
  const facet = resolveBoardLabelFacet(
    {
      groupRef,
      facets: labelSources.facets,
      together,
      bandComputerId,
      sourceCatalog,
      activeSources,
      sk,
    },
    locale
  );
  const sourceStatus = boardSourceStatusSummary(ownerSources);
  const isOffline =
    offline ||
    (ownerSources.length > 0 &&
      activeSources.length === ownerSources.length &&
      activeSources.every(src => src.status === "offline"));
  const multiSource = ownerSources.length > 1;
  const multiComputer =
    new Set(ownerSources.map(src => normalizeComputerId(src.computerId))).size > 1;

  const headView: SessionLabelViewState = {
    ...labelView,
    columnGroup: null,
  };
  const buildLaneHeadSpec = (src: SessionLabelSourceCatalog): BoardStatusLaneHeadSpec => {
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
        label_view: "threads",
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
        scoped.workspaceMatchState === "matched" &&
        scope !== null,
    };
  };

  const onlineActiveSources = isOffline ? [] : activeSources.filter(src => src.status === "ok");
  const offlineActiveSources = isOffline
    ? activeSources
    : activeSources.filter(src => src.status === "offline");
  const deniedOfflineSources = offlineActiveSources.filter(src => {
    if (!groupRef) return isHeadDenied(src.computerId, src.profileId);
    const spec = buildLaneHeadSpec(src);
    return Boolean(gateStore?.isHeadQueryDenied(spec.filters, src.computerId, src.profileId));
  });
  const deniedOfflineKeys = new Set(
    deniedOfflineSources.map(src => sourceCatalogKey(src.computerId, src.profileId))
  );
  const eligibleOfflineSources = offlineActiveSources.filter(
    src => !deniedOfflineKeys.has(sourceCatalogKey(src.computerId, src.profileId))
  );
  const headSpecs = !groupRef ? [] : onlineActiveSources.map(buildLaneHeadSpec);

  return {
    groupRef,
    ownerSources,
    activeSources,
    sharedFacet,
    facet,
    sourceStatus,
    isOffline,
    multiSource,
    multiComputer,
    headView,
    deniedOfflineSources,
    deniedOfflineKeys,
    eligibleOfflineSources,
    headSpecs,
  };
}

export interface BoardStatusLaneHeadEvalResult {
  sourceBuckets: Map<string, readonly SessionLabelBucket[]>;
  missingAxisTotals: Map<string, number>;
  healthySourceKeys: Set<string>;
  headFailedSources: SessionLabelSourceCatalog[];
  headDeniedSources: SessionLabelSourceCatalog[];
  retryableHeadIndices: number[];
  anyHeadLoading: boolean;
  settledHealthyHeads: number;
}

export function assembleBoardStatusLabelLanesResult(
  input: {
    plan: ReturnType<typeof buildBoardStatusLaneHeadPlan>;
    evalResult: BoardStatusLaneHeadEvalResult;
    headQueries: readonly BoardStatusLaneHeadQueryResult[];
    queryClient: QueryClient | undefined;
    scope: DataScope | null;
    bandSource?: ComputerSessionsSource;
    baseFilters: SessionListFilters;
    labelSources: SessionLabelSourcesModel;
    matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
    writableComputers?: ReadonlySet<ComputerId>;
    computerBySessionId?: ReadonlyMap<string, SessionRowComputerInfo>;
  },
  locale: Locale = getLocale()
): SessionsBoardStatusLabelLanesModel {
  const {
    plan,
    evalResult,
    headQueries,
    queryClient,
    scope,
    bandSource,
    baseFilters,
    labelSources,
    matchedWorkspaceIdsByComputer,
    writableComputers,
    computerBySessionId,
  } = input;
  const {
    groupRef,
    ownerSources,
    activeSources,
    sharedFacet,
    facet,
    sourceStatus,
    isOffline,
    multiSource,
    multiComputer,
    headView,
    deniedOfflineKeys,
    eligibleOfflineSources,
  } = plan;
  const {
    sourceBuckets,
    missingAxisTotals,
    healthySourceKeys,
    headFailedSources,
    headDeniedSources,
    retryableHeadIndices,
    anyHeadLoading,
    settledHealthyHeads,
  } = evalResult;

  const offlineBuckets =
    groupRef && eligibleOfflineSources.length > 0
      ? buildOfflineGroupedLabelBuckets(
          {
            computerFacet: facet,
            fallbackFacet: sharedFacet,
            groupRef,
            byProfile: [
              ...new Set(eligibleOfflineSources.map(s => normalizeComputerId(s.computerId))),
            ].flatMap(cid => {
              const filterVariants: SessionListFilters[] = [
                baseFilters,
                ...SESSION_BOARD_COLUMNS.map(col => ({
                  ...baseFilters,
                  board_column: [col.id],
                })),
              ];
              return filterVariants.flatMap(variantFilters =>
                readCachedOfflineLabelMatchesForComputer({
                  queryClient,
                  computerId: cid,
                  scope,
                  matchedWorkspaceIds: matchedWorkspaceIdsByComputer?.get(cid),
                  baseFilters: variantFilters,
                  labelView: headView,
                  labelSources,
                  mode: "list",
                }).byProfile.filter(
                  entry => !deniedOfflineKeys.has(sourceCatalogKey(cid, entry.profileId))
                )
              );
            }),
          },
          locale
        )
      : undefined;

  const eligibleActiveSources = isOffline
    ? eligibleOfflineSources
    : activeSources.filter(src => {
        const sourceKey = sourceCatalogKey(src.computerId, src.profileId);
        if (src.status === "offline") return !deniedOfflineKeys.has(sourceKey);
        return src.status === "ok" && healthySourceKeys.has(sourceKey);
      });

  const laneLabelSources: SessionLabelSourcesModel =
    isOffline && deniedOfflineKeys.size === 0
      ? labelSources
      : {
          ...labelSources,
          sources: eligibleActiveSources,
          bySourceKey: new Map(
            eligibleActiveSources.map(src => [sourceCatalogKey(src.computerId, src.profileId), src])
          ),
        };

  const lanes = groupRef
    ? buildBoardStatusLabelLanes(
        {
          groupRef,
          facet,
          sharedFacet,
          activeSources: eligibleActiveSources,
          sourceBuckets,
          missingAxisTotals,
          multiSource,
          offlineBuckets,
          allOffline: isOffline,
        },
        locale
      )
    : [];

  const laneSources = buildBoardStatusLaneSources({
    activeSources: eligibleActiveSources,
    bandSource,
    matchedWorkspaceIdsByComputer,
    writableComputers,
    computerBySessionId,
  });

  const hasLoadingOwnerSource =
    labelSources.isLoading || ownerSources.some(src => src.status === "loading");
  const hasCatalogFailure =
    sourceStatus.errorSources.length > 0 ||
    sourceStatus.forbiddenSources.length > 0 ||
    sourceStatus.unsupportedSources.length > 0;
  const loading =
    !isOffline &&
    settledHealthyHeads === 0 &&
    !hasCatalogFailure &&
    headFailedSources.length === 0 &&
    headDeniedSources.length === 0 &&
    (anyHeadLoading || hasLoadingOwnerSource);

  const retryFailedCatalogs = () => {
    for (const src of sourceStatus.errorSources) {
      const srcKey = sourceCatalogKey(src.computerId, src.profileId);
      if (labelSources.retrySource) {
        labelSources.retrySource(srcKey);
      } else if (src.profileId) {
        void queryClient?.invalidateQueries({
          queryKey: sessionKeys.forComputer(src.computerId).labelCatalogForProfile(src.profileId),
        });
      } else {
        void queryClient?.invalidateQueries({
          queryKey: sessionKeys.forComputer(src.computerId).labelCatalogs(),
        });
      }
    }
  };

  const retryFailedHeads = () => {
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

  const formatName = (src: SessionLabelSourceCatalog) =>
    formatStatusLaneSourceName(src, multiComputer);
  const catalogFailedNames = [...new Set(sourceStatus.errorSources.map(formatName))];
  const headFailedNames = [...new Set(headFailedSources.map(formatName))];
  const catalogDeniedNames = [...new Set(sourceStatus.forbiddenSources.map(formatName))];
  const headDeniedNames = [...new Set(headDeniedSources.map(formatName))];
  const catalogUnsupportedNames = [...new Set(sourceStatus.unsupportedSources.map(formatName))];
  const offlineNames = [
    ...new Set(
      sourceStatus.offlineSources.flatMap(src =>
        deniedOfflineKeys.has(sourceCatalogKey(src.computerId, src.profileId))
          ? []
          : [formatName(src)]
      )
    ),
  ];
  const deniedNames = [...new Set([...catalogDeniedNames, ...headDeniedNames])];
  const uncountedNames = [
    ...new Set([
      ...catalogFailedNames,
      ...headFailedNames,
      ...deniedNames,
      ...catalogUnsupportedNames,
    ]),
  ];
  const hasDiscoveryIssues = uncountedNames.length > 0;
  const notices: StatusLabelLaneNoticeModel = {
    catalogFailedNames,
    headFailedNames,
    catalogDeniedNames,
    headDeniedNames,
    catalogUnsupportedNames,
    offlineNames,
    deniedNames,
    uncountedNames,
    hasDiscoveryIssues,
    boardPartial:
      hasDiscoveryIssues || offlineNames.length > 0 || hasLoadingOwnerSource || anyHeadLoading,
  };

  return {
    groupRef,
    groupTitle,
    groupNameKey,
    facet,
    lanes,
    laneSources,
    laneLabelSources,
    loading,
    hasLoadingOwnerSource: hasLoadingOwnerSource || anyHeadLoading,
    sourceStatus,
    headFailedSources,
    headDeniedSources,
    notices,
    retryFailedCatalogs,
    retryFailedHeads,
    offline: isOffline,
    multiSource,
    multiComputer,
  };
}
