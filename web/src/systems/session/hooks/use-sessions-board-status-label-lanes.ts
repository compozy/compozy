import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext } from "react";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "./use-computer-sessions-sources";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import { useAcceptValidatedLabeledHeads } from "./use-labeled-head-acceptance";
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
  formatStatusLaneSourceName,
  resolveBoardStatusLaneOwnerSources,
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
import {
  labeledHeadRecoveryQueryOptions,
  type LabeledHeadAcceptanceTarget,
} from "../lib/session-labeled-head-denial";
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

export interface StatusLabelLaneNoticeModel {
  catalogFailedNames: string[];
  headFailedNames: string[];
  catalogDeniedNames: string[];
  headDeniedNames: string[];
  catalogUnsupportedNames: string[];
  offlineNames: string[];
  deniedNames: string[];
  uncountedNames: string[];
  hasDiscoveryIssues: boolean;
  boardPartial: boolean;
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
  hasLoadingOwnerSource: boolean;
  sourceStatus: ReturnType<typeof boardSourceStatusSummary>;
  headFailedSources: SessionLabelSourceCatalog[];
  headDeniedSources: SessionLabelSourceCatalog[];
  notices: StatusLabelLaneNoticeModel;
  retryFailedCatalogs: () => void;
  retryFailedHeads: () => void;
  offline: boolean;
  multiSource: boolean;
  multiComputer: boolean;
}

/**
 * Discovers authoritative Kanban Status label swimlanes (`_uiux.md` §F) across the
 * effective computer & profile scope via `limit=1` `label_view: "threads"` head reads per source
 * (never grouping only a loaded page), validating every grouped head against its source catalog
 * and keeping lane header counts in one stable root/thread unit across open, folded, and no-axis
 * sources.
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
  const gateStore = useLabeledCatalogGateStore(queryClient, Boolean(groupRef));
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
  const facet = resolveBoardLabelFacet({
    groupRef,
    facets: labelSources.facets,
    together,
    bandComputerId,
    sourceCatalog,
    activeSources,
    sk,
  });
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
  const buildLaneHeadSpec = (src: SessionLabelSourceCatalog) => {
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

  const headQueries = useQueries({
    queries: headSpecs.map(spec => ({
      ...sessionCatalogPageQueryOptions(spec.filters, undefined, spec.src.computerId),
      ...labeledHeadRecoveryQueryOptions(
        Boolean(gateStore?.isHeadQueryDenied(spec.filters, spec.src.computerId, spec.src.profileId))
      ),
      enabled: spec.enabled,
    })),
  });

  const sourceBuckets = new Map<string, readonly SessionLabelBucket[]>();
  const missingAxisTotals = new Map<string, number>();
  const healthySourceKeys = new Set<string>();
  const headFailedSources: SessionLabelSourceCatalog[] = [];
  const headDeniedSources: SessionLabelSourceCatalog[] = [...deniedOfflineSources];
  const acceptedHeads: LabeledHeadAcceptanceTarget[] = [];
  const retryableHeadIndices: number[] = [];
  let anyHeadLoading = false;
  let settledHealthyHeads = 0;

  const recordHeadIssue = (src: SessionLabelSourceCatalog, index: number, denied: boolean) => {
    if (denied) headDeniedSources.push(src);
    else {
      headFailedSources.push(src);
      retryableHeadIndices.push(index);
    }
  };

  headSpecs.forEach((spec, index) => {
    if (spec.emptyRemoteMatch || spec.compiled.impossible) {
      settledHealthyHeads += 1;
      healthySourceKeys.add(spec.sk);
      if (spec.compiled.missingGroupingAxis) missingAxisTotals.set(spec.sk, 0);
      else sourceBuckets.set(spec.sk, []);
      return;
    }
    if (!spec.enabled) return;
    const decision =
      gateStore?.evaluateHeadRead(spec.filters, spec.src.computerId, spec.src.profileId) ?? "ok";
    if (decision === "denied") {
      headDeniedSources.push(spec.src);
      return;
    }
    const query = headQueries[index];
    if (!query || query.isLoading) {
      anyHeadLoading = true;
      return;
    }
    if (query.isError) {
      recordHeadIssue(spec.src, index, decision !== "ok" || isBoardForbiddenError(query.error));
      return;
    }
    if (!query.data) {
      recordHeadIssue(spec.src, index, decision !== "ok");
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
      recordHeadIssue(spec.src, index, decision !== "ok");
      return;
    }
    if (decision === "validate_candidate") {
      acceptedHeads.push({
        computerId: spec.src.computerId,
        profileId: spec.src.profileId,
        filters: spec.filters,
      });
    }
    settledHealthyHeads += 1;
    healthySourceKeys.add(spec.sk);
    if (spec.compiled.missingGroupingAxis) {
      missingAxisTotals.set(spec.sk, query.data.page.total!);
    } else if (query.data.label_buckets !== undefined) {
      sourceBuckets.set(spec.sk, query.data.label_buckets);
    }
  });
  useAcceptValidatedLabeledHeads(gateStore, acceptedHeads);

  const offlineBuckets =
    groupRef && eligibleOfflineSources.length > 0
      ? buildOfflineGroupedLabelBuckets({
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
        })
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
    ? buildBoardStatusLabelLanes({
        groupRef,
        facet,
        sharedFacet,
        activeSources: eligibleActiveSources,
        sourceBuckets,
        missingAxisTotals,
        multiSource,
        offlineBuckets,
        allOffline: isOffline,
      })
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
