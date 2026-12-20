import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext } from "react";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "./use-computer-sessions-sources";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import { useAcceptValidatedLabeledHeads } from "./use-labeled-head-acceptance";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import type { resolveBoardLabelFacet } from "../lib/session-board-label-owners";
import {
  isBoardForbiddenError,
  type boardSourceStatusSummary,
} from "../lib/session-board-label-query";
import type { BoardStatusLabelLane } from "../lib/session-board-status-label-lanes";
import {
  assembleBoardStatusLabelLanesResult,
  buildBoardStatusLaneHeadPlan,
  type BoardStatusLaneHeadQueryResult,
  type BoardStatusLaneHeadSpec,
} from "../lib/session-board-status-label-lanes-helpers";
import {
  expectedActiveGroupLabelIds,
  isValidSessionCatalogPageLabelContract,
} from "../lib/session-catalog-label-contract";
import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import type { LabeledCatalogGateStore } from "../lib/session-labeled-catalog-gate";
import {
  labeledHeadRecoveryQueryOptions,
  type LabeledHeadAcceptanceTarget,
} from "../lib/session-labeled-head-denial";
import type {
  SessionLabelBucket,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../lib/session-labels-types";
import type { SessionRowComputerInfo } from "../lib/session-list-computer";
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

function evaluateBoardStatusLaneHeads(
  input: {
    headSpecs: readonly BoardStatusLaneHeadSpec[];
    headQueries: readonly BoardStatusLaneHeadQueryResult[];
    deniedOfflineSources: readonly SessionLabelSourceCatalog[];
    gateStore: LabeledCatalogGateStore | null;
  },
  locale: Locale = getLocale()
) {
  const { headSpecs, headQueries, deniedOfflineSources, gateStore } = input;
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
      recordHeadIssue(
        spec.src,
        index,
        decision === "validate_candidate" || isBoardForbiddenError(query.error)
      );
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
      bucketValidation,
      locale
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

  return {
    sourceBuckets,
    missingAxisTotals,
    healthySourceKeys,
    headFailedSources,
    headDeniedSources,
    acceptedHeads,
    retryableHeadIndices,
    anyHeadLoading,
    settledHealthyHeads,
  };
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
  const locale = useLocale();

  const queryClient = useContext(QueryClientContext);
  const gateStore = useLabeledCatalogGateStore(queryClient, Boolean(labelView.groupBy));
  const plan = buildBoardStatusLaneHeadPlan(
    {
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
    },
    locale
  );

  const headQueries = useQueries({
    queries: plan.headSpecs.map(spec => ({
      ...sessionCatalogPageQueryOptions(spec.filters, undefined, spec.src.computerId),
      ...labeledHeadRecoveryQueryOptions(
        Boolean(gateStore?.isHeadQueryDenied(spec.filters, spec.src.computerId, spec.src.profileId))
      ),
      enabled: spec.enabled,
    })),
  });

  const evalResult = evaluateBoardStatusLaneHeads(
    {
      headSpecs: plan.headSpecs,
      headQueries,
      deniedOfflineSources: plan.deniedOfflineSources,
      gateStore,
    },
    locale
  );
  useAcceptValidatedLabeledHeads(gateStore, evalResult.acceptedHeads);

  return assembleBoardStatusLabelLanesResult(
    {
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
    },
    locale
  );
}
