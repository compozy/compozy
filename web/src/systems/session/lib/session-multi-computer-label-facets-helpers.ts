import type { QueryKey, UseQueryResult } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type {
  ComputerSessionsSource,
  ComputerSessionsSourcesResult,
  SessionCatalogFacetsPayload,
} from "../hooks/use-computer-sessions-sources";
import type { LabelFacetDenialStore } from "./session-label-facet-denial";
import { classifyFacetSpec } from "./session-label-facet-denial";
import { emptyFacetsPayload, mergeFacets } from "./computer-sessions-source-helpers";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import { sourceCatalogKey } from "./session-labels-model";
import {
  translateLabelFiltersForTarget,
  type LabelSourcesLookup,
} from "./session-labels-query-model";
import type { SessionLabelSourceCatalog, SessionLabelViewState } from "./session-labels-types";
import {
  buildComputerPopulationFilters,
  isRemoteSessionScopeDenied,
} from "./session-list-computer-filter";
import { computerReadFilters } from "./session-list-filter";
import type { SessionListShelf } from "./session-list-shelf";
import type { UnlabeledCatalogDenialStore } from "./session-unlabeled-catalog-denial";
import type { SessionListFilters } from "../types";

export interface LabelFacetDeniedEntry {
  id: string;
  sourceKey: string;
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  profileName: string;
  /** Display name for notices: `"Computer (profile)"` on multi-profile computers, else `"Computer"`. */
  name: string;
  /** True when the whole computer lost access (`device_revoked` / `remote_scope_denied`). */
  computerWide?: boolean;
}

export interface LabelFacetFailureEntry extends LabelFacetDeniedEntry {
  retry: () => void;
}

export interface MultiComputerLabelFacetsResult extends ComputerSessionsSourcesResult {
  /** True when at least one eligible computer or profile facet source could not be counted. */
  hasPartialCounts: boolean;
  /** Retryable per-(computer, profile) label facet or catalog failures (excludes 403/denied). */
  failedLabelFacets: readonly LabelFacetFailureEntry[];
  /** Non-retryable per-(computer, profile) denied (403/forbidden) label facet or catalog reads. */
  deniedLabelFacets: readonly LabelFacetDeniedEntry[];
  /** Unavailable `(computer, profile)` source keys (`sourceCatalogKey(computerId, profileId)`). */
  unavailableLabelFacetKeys: ReadonlySet<string>;
}

export type LabelFacetSourcesLookup = LabelSourcesLookup & {
  retrySource?: (sourceKey: string) => void;
};

export interface LabelFacetSpec {
  computerId: ComputerId;
  profileId: string;
  profileName: string;
  sourceKey: string;
  catalogStatus: SessionLabelSourceCatalog["status"];
  archivedStatus: SessionLabelSourceCatalog["archivedLabelsStatus"];
  filters: SessionListFilters;
  enabled: boolean;
  impossible: boolean;
}

const NOOP_RETRY = () => undefined;

const BLOCKED_CATALOG_STATUSES = new Set<SessionLabelSourceCatalog["status"]>([
  "forbidden",
  "offline",
  "error",
  "unsupported",
]);

function hasEmptyRemoteProjectMatch(
  source: ComputerSessionsSource,
  scope: DataScope | null
): boolean {
  return (
    !source.isLocal && scope?.kind === "project" && (source.matchedWorkspaceIds?.length ?? 0) === 0
  );
}

function isConfirmedRemoteNoRepoMatch(
  source: ComputerSessionsSource,
  scope: DataScope | null
): boolean {
  return (
    hasEmptyRemoteProjectMatch(source, scope) &&
    !source.workspacesLoading &&
    !source.workspacesError &&
    source.matchedWorkspaceIds !== null
  );
}

function isRegistryScopeDenied(source: ComputerSessionsSource): boolean {
  return (
    !source.isLocal && "status" in source.computer && isRemoteSessionScopeDenied(source.computer)
  );
}

function toFacetEntry(
  source: Pick<ComputerSessionsSource, "key" | "name">,
  profile: { profileId: string; profileName?: string },
  profileCount: number
): LabelFacetDeniedEntry {
  const profileName = profile.profileName || profile.profileId;
  const sourceKey = sourceCatalogKey(source.key, profile.profileId);
  const name = profileCount <= 1 || !profileName ? source.name : `${source.name} (${profileName})`;
  return {
    id: sourceKey,
    sourceKey,
    computerId: source.key,
    computerName: source.name,
    profileId: profile.profileId,
    profileName,
    name,
  };
}

function buildSourceFacetSpecs(
  source: ComputerSessionsSource,
  catalogs: readonly SessionLabelSourceCatalog[],
  basePopulation: SessionListFilters,
  ctx: {
    scope: DataScope;
    localLens: ProfileScopeParams;
    labelView: SessionLabelViewState;
    labelSources: LabelFacetSourcesLookup;
  }
): LabelFacetSpec[] {
  const { scope, localLens, labelView, labelSources } = ctx;
  const filterOnlyLabelView: SessionLabelViewState = {
    ...labelView,
    groupBy: null,
    columnGroup: null,
    sortGroup: null,
  };
  const sourceBase = computerReadFilters(basePopulation, source.isLocal);
  const emptyProjectMatch = hasEmptyRemoteProjectMatch(source, scope);
  const confirmedNoRepoMatch = isConfirmedRemoteNoRepoMatch(source, scope);
  return catalogs.map(catalog => {
    const blocked = BLOCKED_CATALOG_STATUSES.has(catalog.status);
    const translated = blocked
      ? { filters: sourceBase, enabled: false, impossible: false }
      : translateLabelFiltersForTarget({
          baseFilters: sourceBase,
          computerId: source.key,
          profileId: catalog.profileId,
          labelView: filterOnlyLabelView,
          labelSources,
          mode: "list",
          isPinnedQuery: false,
        });
    const scopedFilters = source.isLocal
      ? sessionCatalogScopedFilters(scope, translated.filters, {
          ...localLens,
          all_profiles: undefined,
          profile: catalog.profileId,
        })
      : scope.kind === "project"
        ? {
            ...translated.filters,
            all_workspaces: true,
            ...(source.matchedWorkspaceIds?.length
              ? { workspace_ids: [...source.matchedWorkspaceIds] }
              : {}),
            profile: catalog.profileId,
          }
        : sessionCatalogScopedFilters(
            scope.kind === "user" ? scope : { kind: "all" },
            translated.filters,
            { profile: catalog.profileId }
          );
    return {
      computerId: source.key,
      profileId: catalog.profileId,
      profileName: catalog.profileName || catalog.profileId,
      sourceKey: sourceCatalogKey(source.key, catalog.profileId),
      catalogStatus: catalog.status,
      archivedStatus: catalog.archivedLabelsStatus,
      filters: scopedFilters,
      enabled: !blocked && translated.enabled && !emptyProjectMatch,
      impossible: !blocked && (translated.impossible || confirmedNoRepoMatch),
    };
  });
}

function unknownCountSource(
  source: ComputerSessionsSource,
  overrides: Partial<ComputerSessionsSource> = {}
): ComputerSessionsSource {
  return {
    ...source,
    facets: undefined,
    count: null,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    ...overrides,
  };
}

function countedSource(
  source: ComputerSessionsSource,
  merged: SessionCatalogFacetsPayload,
  retry?: () => void
): ComputerSessionsSource {
  return {
    ...source,
    facets: merged,
    count: merged.facets.all,
    needsYou: merged.facets.needs_you,
    working: merged.facets.working,
    laterCount: merged.later ?? 0,
    ...(retry ? { retry } : {}),
  };
}

export function buildLabelFacetSpecPlan(options: {
  active: boolean;
  computerSources: ComputerSessionsSourcesResult;
  scope: DataScope | null;
  localLens: ProfileScopeParams;
  shelf: SessionListShelf;
  showAutomation: boolean;
  filterParams: SessionListFilters;
  search?: string;
  worktreeId?: string;
  labelView: SessionLabelViewState | undefined;
  labelSources: LabelFacetSourcesLookup;
}) {
  const { active, computerSources, scope, localLens, labelView, labelSources } = options;
  const catalogsByComputer = new Map<ComputerId, SessionLabelSourceCatalog[]>();
  for (const item of labelSources.sources) {
    const cid = normalizeComputerId(item.computerId);
    const list = catalogsByComputer.get(cid);
    if (list) list.push(item);
    else catalogsByComputer.set(cid, [item]);
  }
  const specs: LabelFacetSpec[] = [];
  if (active && scope !== null && labelView !== undefined) {
    const basePopulation = buildComputerPopulationFilters(options);
    const ctx = { scope, localLens, labelView, labelSources };
    for (const source of computerSources.sources) {
      if (source.read !== "ok") continue;
      const catalogs = catalogsByComputer.get(normalizeComputerId(source.key)) ?? [];
      if (hasEmptyRemoteProjectMatch(source, scope)) continue;
      specs.push(...buildSourceFacetSpecs(source, catalogs, basePopulation, ctx));
    }
  }
  return { catalogsByComputer, specs };
}

export function overlayMultiComputerLabelFacets(input: {
  active: boolean;
  labelViewActive: boolean;
  computerSources: ComputerSessionsSourcesResult;
  scope: DataScope | null;
  labelSources: LabelFacetSourcesLookup;
  catalogsByComputer: ReadonlyMap<ComputerId, SessionLabelSourceCatalog[]>;
  specs: readonly LabelFacetSpec[];
  queryConfigs: readonly { queryKey: QueryKey }[];
  queries: readonly UseQueryResult<SessionCatalogFacetsPayload>[];
  denialStore: UnlabeledCatalogDenialStore | null;
  facetDenialStore: LabelFacetDenialStore | null;
}) {
  const {
    active,
    labelViewActive,
    computerSources,
    scope,
    labelSources,
    catalogsByComputer,
    specs,
    queryConfigs,
    queries,
    denialStore,
    facetDenialStore,
  } = input;

  const addedUncounted: string[] = [];
  const failedLabelFacets: LabelFacetFailureEntry[] = [];
  const deniedLabelFacets: LabelFacetDeniedEntry[] = [];
  const unavailableLabelFacetKeys = new Set<string>();

  const denyWholeComputer = (
    source: ComputerSessionsSource,
    catalogs: readonly SessionLabelSourceCatalog[]
  ): ComputerSessionsSource => {
    addedUncounted.push(source.name);
    const deniedTargets = catalogs.length > 0 ? catalogs : [{ profileId: "", profileName: "" }];
    for (const catalog of deniedTargets) {
      const entry: LabelFacetDeniedEntry = {
        ...toFacetEntry(source, catalog, deniedTargets.length),
        computerWide: true,
      };
      unavailableLabelFacetKeys.add(entry.sourceKey);
      deniedLabelFacets.push(entry);
    }
    return unknownCountSource(source, {
      read: "denied",
      canOperate: false,
      canCreate: false,
      retry: NOOP_RETRY,
    });
  };

  const sources: readonly ComputerSessionsSource[] =
    !active && !labelViewActive
      ? computerSources.sources
      : computerSources.sources.map(source => {
          const catalogs = catalogsByComputer.get(normalizeComputerId(source.key)) ?? [];
          if (source.read === "denied" || isRegistryScopeDenied(source)) {
            return denyWholeComputer(source, catalogs);
          }
          if (source.read === "ok" && isConfirmedRemoteNoRepoMatch(source, scope)) {
            return active ? countedSource(source, emptyFacetsPayload()) : source;
          }
          if (denialStore?.isDenied(source.key)) return denyWholeComputer(source, catalogs);
          if (source.read === "offline" || source.read === "offline_empty") {
            addedUncounted.push(source.name);
            for (const catalog of catalogs) {
              unavailableLabelFacetKeys.add(sourceCatalogKey(source.key, catalog.profileId));
            }
            return unknownCountSource(source);
          }
          if (source.read !== "ok") {
            return catalogs.length > 0 && catalogs.every(c => c.status === "forbidden")
              ? denyWholeComputer(source, catalogs)
              : source;
          }
          if (!active) return source;

          const matchedIndices: number[] = [];
          for (let i = 0; i < specs.length; i++) {
            if (specs[i]!.computerId === source.key) matchedIndices.push(i);
          }
          if (matchedIndices.length === 0) {
            addedUncounted.push(source.name);
            return unknownCountSource(source);
          }

          const profileCount = matchedIndices.length;
          const classifiedSpecs = matchedIndices.map(index => ({
            spec: specs[index]!,
            classified: classifyFacetSpec(
              specs[index]!,
              queries[index],
              facetDenialStore?.isDeniedKey(queryConfigs[index]!.queryKey) ?? false
            ),
          }));
          if (
            classifiedSpecs.some(
              item => item.classified.kind === "denied" && item.classified.computerWide
            )
          ) {
            return denyWholeComputer(source, catalogs);
          }

          const healthyPayloads: SessionCatalogFacetsPayload[] = [];
          const retryCallbacks: Array<() => void> = [];
          const unavailableProfileNames: string[] = [];
          let deniedCount = 0;

          for (const { spec, classified } of classifiedSpecs) {
            if (classified.kind === "healthy") {
              healthyPayloads.push(classified.payload);
              continue;
            }
            const entry = toFacetEntry(source, spec, profileCount);
            unavailableProfileNames.push(entry.name);
            unavailableLabelFacetKeys.add(entry.sourceKey);

            if (classified.kind === "denied") {
              deniedCount += 1;
              deniedLabelFacets.push(entry);
            } else if (classified.kind === "query_error" || classified.kind === "catalog_error") {
              const retryOne =
                classified.kind === "query_error"
                  ? () => void classified.query.refetch()
                  : () => labelSources.retrySource?.(spec.sourceKey);
              retryCallbacks.push(retryOne);
              failedLabelFacets.push({ ...entry, retry: retryOne });
            }
          }

          const retryFailedOnly =
            retryCallbacks.length > 0
              ? () => {
                  for (const run of retryCallbacks) run();
                }
              : NOOP_RETRY;

          if (unavailableProfileNames.length === 0) {
            return countedSource(source, mergeFacets(healthyPayloads));
          }
          if (healthyPayloads.length === 0) {
            const allDenied = deniedCount === profileCount;
            addedUncounted.push(source.name);
            return unknownCountSource(source, {
              ...(allDenied ? { canOperate: false, canCreate: false } : {}),
              retry: allDenied ? NOOP_RETRY : retryFailedOnly,
            });
          }

          addedUncounted.push(...unavailableProfileNames);
          const mergedHealthy = mergeFacets(healthyPayloads);
          // Keep true zero distinct: if healthy profiles sum to 0 while a sibling is unavailable,
          // keep count unknown (`null`) and `facets: undefined` so filter-empty checks never fire falsely.
          if (mergedHealthy.facets.all === 0) {
            return unknownCountSource(source, { retry: retryFailedOnly });
          }
          return countedSource(source, mergedHealthy, retryFailedOnly);
        });

  const deniedRowTargets =
    active || labelViewActive
      ? deniedLabelFacets
          .map(entry =>
            entry.computerWide
              ? `${normalizeComputerId(entry.computerId)}\u0000${entry.profileId}\u0000computer`
              : `${normalizeComputerId(entry.computerId)}\u0000${entry.profileId}`
          )
          .sort()
          .join("\n")
      : "";

  return {
    sources,
    addedUncounted,
    failedLabelFacets,
    deniedLabelFacets,
    unavailableLabelFacetKeys,
    deniedRowTargets,
  };
}

export function buildMultiComputerLabelFacetsResult(input: {
  active: boolean;
  labelViewActive: boolean;
  computerSources: ComputerSessionsSourcesResult;
  overlay: ReturnType<typeof overlayMultiComputerLabelFacets>;
}): MultiComputerLabelFacetsResult {
  const { active, labelViewActive, computerSources, overlay } = input;
  const baseUncounted = computerSources.uncountedNames ?? [];
  if (!active && !labelViewActive) {
    return {
      ...computerSources,
      uncountedNames: baseUncounted,
      hasPartialCounts: baseUncounted.length > 0,
      failedLabelFacets: [],
      deniedLabelFacets: [],
      unavailableLabelFacetKeys: new Set<string>(),
    };
  }
  const uncountedNames =
    overlay.addedUncounted.length > 0
      ? [...new Set([...baseUncounted, ...overlay.addedUncounted])]
      : baseUncounted;
  return {
    ...computerSources,
    sources: overlay.sources,
    uncountedNames,
    hasPartialCounts:
      uncountedNames.length > 0 ||
      overlay.failedLabelFacets.length > 0 ||
      overlay.deniedLabelFacets.length > 0 ||
      overlay.unavailableLabelFacetKeys.size > 0,
    failedLabelFacets: overlay.failedLabelFacets,
    deniedLabelFacets: overlay.deniedLabelFacets,
    unavailableLabelFacetKeys: overlay.unavailableLabelFacetKeys,
  };
}
