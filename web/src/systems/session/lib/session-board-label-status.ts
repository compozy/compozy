import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope, WorkspacePayload } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type { SessionsBoardColumnView, SessionsBoardShelf } from "../hooks/use-sessions-board";
import { SESSION_BOARD_COLUMNS } from "./session-board-contract";
import { findFacetByGroupRef, sourceCatalogKey } from "./session-labels-model";
import {
  compileLabelReadForSource,
  stripLabelQueryParams,
  type LabelSourcesLookup,
} from "./session-labels-query-model";
import type {
  SessionLabelRef,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "./session-labels-types";
import { hasActiveLabelFilters } from "./session-labels-view-state";
import type { SessionListGroupSpec } from "./session-list-groups";
import { sessionBoardSort, type SessionListSort } from "./session-list-preferences";
import type { SessionListFilters } from "../types";

export type BoardLabelStatusGate =
  | { kind: "unconstrained" }
  | { kind: "ready"; singleParams?: SessionListFilters }
  | { kind: "loading" }
  | { kind: "denied" }
  | { kind: "blocked"; retry?: () => void }
  | { kind: "impossible" };

/** Per-lane or per-band multi-profile label reader descriptor (`useTogetherBoardColumns`). */
export interface SessionsBoardLabelLaneRead {
  source: ComputerSessionsSource;
  scope: DataScope | null;
  shared: SessionListFilters;
  localLens: ProfileScopeParams;
  sort: SessionListSort;
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
  gate: BoardLabelStatusGate;
}

const NOOP = () => undefined;

export function hasStatusBoardLabelConstraints(labelView?: SessionLabelViewState): boolean {
  return Boolean(labelView && (hasActiveLabelFilters(labelView) || labelView.sortGroup !== null));
}

/**
 * Kanban Status swimlanes and Label Columns only accept Single-select label groups
 * (`_uiux.md` §F). Returns `false` for `null` or any Multiple group (either by cached fallback
 * mode or by the resolved facet's mode).
 */
export function isBoardSingleLabelGroup(
  groupRef: SessionLabelRef | null | undefined,
  labelSources?: LabelSourcesLookup
): boolean {
  if (!groupRef) return false;
  if (groupRef.fallbackGroupMode === "multiple") return false;
  if (labelSources) {
    const facet = findFacetByGroupRef(labelSources.facets, groupRef);
    if (facet && facet.mode === "multiple") return false;
  }
  return true;
}

export function emptyBoardShelf(): SessionsBoardShelf {
  return {
    sessions: [],
    loading: false,
    failure: null,
    retrying: false,
    fetching: false,
    hasMore: false,
    loadingMore: false,
    loadMore: NOOP,
    retry: NOOP,
    total: 0,
    count: 0,
  };
}

export function loadingBoardShelf(): SessionsBoardShelf {
  return {
    ...emptyBoardShelf(),
    loading: true,
    fetching: true,
    total: undefined,
    count: undefined,
  };
}

export function blockedBoardShelf(retry?: () => void): SessionsBoardShelf {
  return {
    ...emptyBoardShelf(),
    failure: "initial",
    canRetry: retry !== undefined,
    retry: retry ?? NOOP,
    total: undefined,
    count: undefined,
  };
}

export function deniedBoardShelf(): SessionsBoardShelf {
  return { ...emptyBoardShelf(), denied: true, total: undefined, count: undefined };
}

export function gatedBoardColumns(
  gate: BoardLabelStatusGate,
  resolved: SessionsBoardColumnView[]
): SessionsBoardColumnView[] {
  if (gate.kind === "unconstrained" || gate.kind === "ready") return resolved;
  const template =
    gate.kind === "loading"
      ? loadingBoardShelf()
      : gate.kind === "denied"
        ? deniedBoardShelf()
        : gate.kind === "blocked"
          ? blockedBoardShelf(gate.retry)
          : emptyBoardShelf();
  return SESSION_BOARD_COLUMNS.map(({ id, label }) => ({ ...template, id, label }));
}

export function gatedBoardShelf(
  gate: BoardLabelStatusGate,
  resolved: SessionsBoardShelf
): SessionsBoardShelf {
  if (gate.kind === "unconstrained" || gate.kind === "ready") return resolved;
  if (gate.kind === "loading") return loadingBoardShelf();
  if (gate.kind === "denied") return deniedBoardShelf();
  if (gate.kind === "blocked") return blockedBoardShelf(gate.retry);
  return emptyBoardShelf();
}

export function buildLocalFallbackBoardSource(
  local: ComputerSessionsSource["computer"],
  workspaces: readonly WorkspacePayload[]
): ComputerSessionsSource {
  return {
    key: LOCAL_COMPUTER_ID,
    isLocal: true,
    name: local.name,
    computer: local,
    read: "ok",
    detail: "",
    canOperate: true,
    canCreate: true,
    facets: undefined,
    count: null,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    workspaces,
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: null,
    retry: NOOP,
  };
}

/**
 * Compiles and gates single concrete local-profile Status + Later/Archive reads.
 * Never falls back to unfiltered reads or cached ordinary cards when a catalog is loading,
 * failed, denied, unsupported, or offline without a confirmed revision, and short-circuits
 * proven impossible predicates to true empty without issuing session requests.
 */
export function evaluateSingleProfileBoardLabelGate(options: {
  computerId: ComputerId;
  profileId: string;
  labelView?: SessionLabelViewState;
  labelSources?: SessionLabelSourcesModel;
}): BoardLabelStatusGate {
  const { computerId, profileId, labelView, labelSources } = options;
  if (!hasStatusBoardLabelConstraints(labelView)) return { kind: "unconstrained" };
  if (!labelSources) return { kind: "blocked" };

  const source = labelSources.bySourceKey.get(sourceCatalogKey(computerId, profileId));
  if (!source) {
    return labelSources.isLoading ? { kind: "loading" } : { kind: "blocked" };
  }
  if (source.status === "loading") return { kind: "loading" };

  const compiled = compileLabelReadForSource({
    view: { ...labelView!, columnGroup: null, groupBy: null },
    facets: labelSources.facets,
    source,
    mode: "board",
    useCommonSortOrder: false,
  });
  if (compiled.blockedByCatalog) {
    if (source.archivedLabelsStatus === "loading") return { kind: "loading" };
    const sourceKey = sourceCatalogKey(computerId, profileId);
    const retryable = source.status === "error" || source.archivedLabelsStatus === "error";
    return {
      kind: "blocked",
      ...(retryable ? { retry: () => labelSources.retrySource?.(sourceKey) } : {}),
    };
  }
  if (compiled.impossible) return { kind: "impossible" };
  return { kind: "ready", singleParams: compiled.params };
}

/**
 * Evaluates aggregate Status + Later/Archive catalog readiness across multi-profile local
 * (`All profiles`), isolated single remote peer, and multi-computer Together views.
 * Never applies a local concrete profile lens to a remote peer.
 */
export function evaluateMultiSourceBoardLabelGate(options: {
  sources: readonly ComputerSessionsSource[];
  localLens: ProfileScopeParams;
  labelView?: SessionLabelViewState;
  labelSources?: SessionLabelSourcesModel;
}): BoardLabelStatusGate {
  const { sources, localLens, labelView, labelSources } = options;
  if (!hasStatusBoardLabelConstraints(labelView)) return { kind: "unconstrained" };
  if (!labelSources) return { kind: "blocked" };

  const activeSources = sources.filter(source => source.read === "ok" || source.read === "offline");
  if (activeSources.length === 0) {
    if (sources.some(source => source.read === "connecting")) return { kind: "loading" };
    if (sources.length > 0 && sources.every(source => source.read === "denied")) {
      return { kind: "denied" };
    }
    const retries = sources.filter(source => source.read === "failed");
    return {
      kind: "blocked",
      ...(retries.length > 0
        ? {
            retry: () => {
              for (const source of retries) source.retry();
            },
          }
        : {}),
    };
  }

  const concreteLocalProfile =
    "profile" in localLens && localLens.profile ? localLens.profile : null;
  const participating: SessionLabelSourceCatalog[] = [];
  for (const source of activeSources) {
    for (const catalog of labelSources.sources) {
      if (catalog.computerId !== source.key) continue;
      if (source.isLocal && concreteLocalProfile && catalog.profileId !== concreteLocalProfile) {
        continue;
      }
      participating.push(catalog);
    }
  }

  const useCommonSortOrder = participating.length > 1;
  let runnableCount = 0;
  let impossibleCount = 0;
  let loadingCount = 0;
  let errorCount = 0;
  let forbiddenCount = 0;
  let nonRetryableBlockedCount = 0;
  const retryables: Array<() => void> = [];

  for (const catalog of participating) {
    if (catalog.status === "loading") {
      loadingCount += 1;
      continue;
    }
    if (catalog.status === "error") {
      errorCount += 1;
      const sk = sourceCatalogKey(catalog.computerId, catalog.profileId);
      retryables.push(() => labelSources.retrySource?.(sk));
      continue;
    }
    if (catalog.status === "forbidden") {
      forbiddenCount += 1;
      continue;
    }
    if (
      catalog.status === "unsupported" ||
      (catalog.status === "offline" && catalog.revision === "")
    ) {
      nonRetryableBlockedCount += 1;
      continue;
    }
    const compiled = compileLabelReadForSource({
      view: { ...labelView!, columnGroup: null, groupBy: null },
      facets: labelSources.facets,
      source: catalog,
      mode: "board",
      useCommonSortOrder,
    });
    if (compiled.impossible) {
      impossibleCount += 1;
    } else if (compiled.blockedByCatalog) {
      if (catalog.archivedLabelsStatus === "loading") {
        loadingCount += 1;
      } else {
        errorCount += 1;
        const sk = sourceCatalogKey(catalog.computerId, catalog.profileId);
        retryables.push(() => labelSources.retrySource?.(sk));
      }
    } else {
      runnableCount += 1;
    }
  }

  if (runnableCount > 0) return { kind: "ready" };
  if (
    impossibleCount > 0 &&
    loadingCount === 0 &&
    errorCount === 0 &&
    forbiddenCount === 0 &&
    nonRetryableBlockedCount === 0
  ) {
    return { kind: "impossible" };
  }
  if (loadingCount > 0 || (participating.length === 0 && labelSources.isLoading)) {
    return { kind: "loading" };
  }
  if (forbiddenCount > 0 && errorCount === 0 && nonRetryableBlockedCount === 0) {
    return { kind: "denied" };
  }
  return {
    kind: "blocked",
    ...(retryables.length > 0
      ? {
          retry: () => {
            for (const fn of retryables) fn();
          },
        }
      : {}),
  };
}

function scopedLabelSourcesForComputer(
  labelSources: SessionLabelSourcesModel,
  computerId: ComputerId,
  profileId?: string
): SessionLabelSourcesModel {
  const filtered = labelSources.sources.filter(
    catalog =>
      catalog.computerId === computerId &&
      (profileId === undefined || catalog.profileId === profileId)
  );
  return {
    ...labelSources,
    sources: filtered,
    bySourceKey: new Map(
      filtered.map(catalog => [sourceCatalogKey(catalog.computerId, catalog.profileId), catalog])
    ),
  };
}

/**
 * Builds a multi-profile label reader descriptor for one Project or Profile swimlane when
 * label filters or label sort are active. Honors actual project membership on the target
 * computer and every eligible profile (never picking an arbitrary first profile or mixing
 * `all_profiles` with label parameters).
 */
export function buildBoardLabelLaneRead(options: {
  group: SessionListGroupSpec;
  source: ComputerSessionsSource;
  boardScope: DataScope | null;
  localLens: ProfileScopeParams;
  shared: SessionListFilters;
  sort: SessionListSort;
  labelView?: SessionLabelViewState;
  labelSources?: SessionLabelSourcesModel;
}): SessionsBoardLabelLaneRead | undefined {
  const { group, source, boardScope, localLens, shared, sort, labelView, labelSources } = options;
  if (!hasStatusBoardLabelConstraints(labelView) || !labelView) return undefined;

  const effectiveSort = sessionBoardSort(sort);
  const cleanShared: SessionListFilters = {
    ...stripLabelQueryParams(shared),
    sort: effectiveSort,
  };

  if (!labelSources) {
    return {
      source,
      scope: group.scope,
      shared: cleanShared,
      localLens,
      sort: effectiveSort,
      labelView,
      labelSources: {
        sources: [],
        bySourceKey: new Map(),
        facets: [],
        hasAnySupportedSource: false,
        allUnsupported: false,
        isLoading: false,
        retrySource: NOOP,
        confirmedGroupInvalidation: () => ({ invalid: false }),
      },
      gate: { kind: "blocked", retry: NOOP },
    };
  }

  if (group.kind === "profile") {
    const profileId =
      group.pair?.profile ??
      ("profile" in group.lens && group.lens.profile ? group.lens.profile : null);
    if (!profileId) {
      return {
        source,
        scope: boardScope,
        shared: cleanShared,
        localLens: { all_profiles: true },
        sort: effectiveSort,
        labelView,
        labelSources: scopedLabelSourcesForComputer(labelSources, source.key, ""),
        gate: { kind: "blocked", retry: NOOP },
      };
    }
    const laneSources = scopedLabelSourcesForComputer(labelSources, source.key, profileId);
    const laneLocalLens: ProfileScopeParams = { profile: profileId };
    return {
      source,
      scope: boardScope,
      shared: cleanShared,
      localLens: laneLocalLens,
      sort: effectiveSort,
      labelView,
      labelSources: laneSources,
      gate: evaluateMultiSourceBoardLabelGate({
        sources: [source],
        localLens: laneLocalLens,
        labelView,
        labelSources: laneSources,
      }),
    };
  }

  // Project lane: pin remote workspace matching to this lane's exact workspace id so
  // `boardFiltersForSource` scopes every eligible profile on this computer to this project only.
  const laneSource: ComputerSessionsSource =
    !source.isLocal && group.scope.kind === "project"
      ? { ...source, matchedWorkspaceIds: [group.scope.workspaceId] }
      : source;
  const laneLocalLens: ProfileScopeParams = source.isLocal ? localLens : { all_profiles: true };
  const laneSources = scopedLabelSourcesForComputer(labelSources, source.key);
  return {
    source: laneSource,
    scope: group.scope,
    shared: cleanShared,
    localLens: laneLocalLens,
    sort: effectiveSort,
    labelView,
    labelSources: laneSources,
    gate: evaluateMultiSourceBoardLabelGate({
      sources: [laneSource],
      localLens: laneLocalLens,
      labelView,
      labelSources: laneSources,
    }),
  };
}

/**
 * Builds a multi-profile label reader descriptor for one ungrouped Separate computer band
 * when label filters or label sort are active.
 */
export function buildBoardLabelBandRead(options: {
  source: ComputerSessionsSource;
  scope: DataScope | null;
  localLens: ProfileScopeParams;
  shared: SessionListFilters;
  sort: SessionListSort;
  labelView?: SessionLabelViewState;
  labelSources?: SessionLabelSourcesModel;
}): SessionsBoardLabelLaneRead | undefined {
  const { source, scope, localLens, shared, sort, labelView, labelSources } = options;
  if (!hasStatusBoardLabelConstraints(labelView) || !labelView || !labelSources) return undefined;

  const effectiveSort = sessionBoardSort(sort);
  const cleanShared: SessionListFilters = {
    ...stripLabelQueryParams(shared),
    sort: effectiveSort,
  };
  const bandSources = scopedLabelSourcesForComputer(labelSources, source.key);
  const bandLocalLens: ProfileScopeParams = source.isLocal ? localLens : { all_profiles: true };
  return {
    source,
    scope,
    shared: cleanShared,
    localLens: bandLocalLens,
    sort: effectiveSort,
    labelView,
    labelSources: bandSources,
    gate: evaluateMultiSourceBoardLabelGate({
      sources: [source],
      localLens: bandLocalLens,
      labelView,
      labelSources: bandSources,
    }),
  };
}
