import { useQueries, type UseQueryResult } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { sessionFacetsOptions } from "../lib/session-catalog-options";
import { sessionCatalogScopedFilters } from "../lib/session-catalog-scope";
import { sourceCatalogKey } from "../lib/session-labels-model";
import {
  translateLabelFiltersForTarget,
  type LabelSourcesLookup,
} from "../lib/session-labels-query-model";
import type { SessionLabelSourceCatalog, SessionLabelViewState } from "../lib/session-labels-types";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import {
  buildComputerPopulationFilters,
  isRemoteSessionScopeDenied,
} from "../lib/session-list-computer-filter";
import { computerReadFilters } from "../lib/session-list-filter";
import type { SessionListShelf } from "../lib/session-list-shelf";
import type { SessionListFilters } from "../types";
import type {
  ComputerSessionsSource,
  ComputerSessionsSourcesResult,
  SessionCatalogFacetsPayload,
} from "./use-computer-sessions-sources";

export interface LabelFacetDeniedEntry {
  id: string;
  sourceKey: string;
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  profileName: string;
  /** Display name for notices: `"Computer (profile)"` on multi-profile computers, else `"Computer"`. */
  name: string;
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

type LabelFacetSourcesLookup = LabelSourcesLookup & { retrySource?: (sourceKey: string) => void };
type FacetCounts = SessionCatalogFacetsPayload["facets"];

interface LabelFacetSpec {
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

type ClassifiedSpec =
  | { kind: "healthy"; payload: SessionCatalogFacetsPayload }
  | { kind: "query_error"; query: UseQueryResult<SessionCatalogFacetsPayload> }
  | { kind: "catalog_error" | "denied" | "offline" | "unsupported" | "loading" };

const NOOP_RETRY = () => undefined;

const FACET_SCALARS = [
  "all",
  "working",
  "needs_you",
  "idle",
  "finished",
  "terminal_approvals",
  "instances_needing_attention",
] as const;
const BOARD_SCALARS = ["needs_you", "working", "waiting", "in_review", "done"] as const;

function emptyFacetCounts(): FacetCounts {
  return {
    all: 0,
    working: 0,
    needs_you: 0,
    idle: 0,
    finished: 0,
    terminal_approvals: 0,
    instances_needing_attention: 0,
    board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
  };
}

function addFacetCounts(target: FacetCounts, next: FacetCounts) {
  for (const key of FACET_SCALARS) target[key] += next[key];
  for (const key of BOARD_SCALARS) target.board[key] += next.board[key];
}

function emptyFacetsPayload(): SessionCatalogFacetsPayload {
  return { facets: emptyFacetCounts(), by_workspace: [], by_profile: [], later: 0 };
}

function mergeFacets(
  payloads: readonly SessionCatalogFacetsPayload[]
): SessionCatalogFacetsPayload {
  if (payloads.length === 0) return emptyFacetsPayload();
  if (payloads.length === 1) return payloads[0]!;
  const merged = emptyFacetsPayload();
  const byWorkspace = new Map<string, FacetCounts>();
  const byProfile = new Map<string, FacetCounts>();
  for (const item of payloads) {
    addFacetCounts(merged.facets, item.facets);
    merged.later = (merged.later ?? 0) + (item.later ?? 0);
    for (const row of item.by_workspace ?? []) {
      const existing = byWorkspace.get(row.workspace_id) ?? emptyFacetCounts();
      addFacetCounts(existing, row.facets);
      byWorkspace.set(row.workspace_id, existing);
    }
    for (const row of item.by_profile ?? []) {
      const existing = byProfile.get(row.profile_id) ?? emptyFacetCounts();
      addFacetCounts(existing, row.facets);
      byProfile.set(row.profile_id, existing);
    }
  }
  merged.by_workspace = [...byWorkspace].map(([workspace_id, facets]) => ({
    workspace_id,
    facets,
  }));
  merged.by_profile = [...byProfile].map(([profile_id, facets]) => ({ profile_id, facets }));
  return merged;
}

function isDeniedFacetError(error: unknown): boolean {
  if (!error || typeof error !== "object") return false;
  const code = Reflect.get(error, "code");
  return (
    Reflect.get(error, "status") === 403 ||
    code === "device_revoked" ||
    code === "remote_scope_denied"
  );
}

function isRemoteNoRepoMatch(source: ComputerSessionsSource, scope: DataScope | null): boolean {
  return (
    !source.isLocal && scope?.kind === "project" && (source.matchedWorkspaceIds?.length ?? 0) === 0
  );
}

function isSourceScopeDenied(
  source: ComputerSessionsSource,
  catalogs: readonly SessionLabelSourceCatalog[]
): boolean {
  const computerDenied =
    !source.isLocal && "status" in source.computer && isRemoteSessionScopeDenied(source.computer);
  return computerDenied || (catalogs.length > 0 && catalogs.every(c => c.status === "forbidden"));
}

const BLOCKED_CATALOG_STATUSES = new Set<SessionLabelSourceCatalog["status"]>([
  "forbidden",
  "offline",
  "error",
  "unsupported",
]);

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

function classifyFacetSpec(
  spec: LabelFacetSpec,
  query: UseQueryResult<SessionCatalogFacetsPayload> | undefined
): ClassifiedSpec {
  if (spec.catalogStatus === "forbidden") return { kind: "denied" };
  if (spec.catalogStatus === "offline") return { kind: "offline" };
  if (spec.catalogStatus === "unsupported") return { kind: "unsupported" };
  if (spec.catalogStatus === "error") return { kind: "catalog_error" };
  if (spec.impossible) return { kind: "healthy", payload: emptyFacetsPayload() };
  if (!spec.enabled) {
    // Disabled specs must never read stale cached query data.
    return { kind: spec.archivedStatus === "error" ? "catalog_error" : "loading" };
  }
  if (!query) return { kind: "loading" };
  // Check error before data so failed background refreshes with stale cached data never count.
  if (query.isError) {
    return isDeniedFacetError(query.error) ? { kind: "denied" } : { kind: "query_error", query };
  }
  if (query.isSuccess && query.data !== undefined) {
    return { kind: "healthy", payload: query.data };
  }
  return { kind: "loading" };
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
  const sourceBase = computerReadFilters(basePopulation, source.isLocal);
  const noRepoMatch = isRemoteNoRepoMatch(source, scope);
  return catalogs.map(catalog => {
    const blocked = BLOCKED_CATALOG_STATUSES.has(catalog.status);
    const translated = blocked
      ? { filters: sourceBase, enabled: false, impossible: false }
      : translateLabelFiltersForTarget({
          baseFilters: sourceBase,
          computerId: source.key,
          profileId: catalog.profileId,
          labelView,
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
      enabled: !blocked && translated.enabled && !noRepoMatch,
      impossible: !blocked && (translated.impossible || noRepoMatch),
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

/**
 * Overlays per-(computer, profile) label-filtered facet counts onto `ComputerSessionsSourcesResult`
 * whenever label filters are active so Separate section headers, Together project/profile groups,
 * and footer totals sum only exact successful eligible facets, omit offline/failed/denied/stale
 * profiles without falling back to unfiltered totals, and keep true zero distinct from partial reads.
 */
export function useMultiComputerLabelFacets(options: {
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
}): MultiComputerLabelFacetsResult {
  const { computerSources, scope, localLens, labelView, labelSources } = options;
  const hasFilters = labelView !== undefined && hasActiveLabelFilters(labelView);
  const active = computerSources.hasRemoteComputers && scope !== null && hasFilters;
  const labelViewActive =
    computerSources.hasRemoteComputers &&
    labelView !== undefined &&
    (hasFilters || labelView.sortGroup !== null || labelView.groupBy !== null);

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
      if (isRemoteNoRepoMatch(source, scope) && !isSourceScopeDenied(source, catalogs)) continue;
      specs.push(...buildSourceFacetSpecs(source, catalogs, basePopulation, ctx));
    }
  }

  const queries = useQueries({
    queries: specs.map(spec => ({
      ...sessionFacetsOptions(spec.filters, spec.computerId),
      enabled: active && spec.enabled,
    })),
  });

  if (!active && !labelViewActive) {
    return {
      ...computerSources,
      hasPartialCounts: computerSources.uncountedNames.length > 0,
      failedLabelFacets: [],
      deniedLabelFacets: [],
      unavailableLabelFacetKeys: new Set<string>(),
    };
  }

  const addedUncounted: string[] = [];
  const failedLabelFacets: LabelFacetFailureEntry[] = [];
  const deniedLabelFacets: LabelFacetDeniedEntry[] = [];
  const unavailableLabelFacetKeys = new Set<string>();

  const sources: ComputerSessionsSource[] = computerSources.sources.map(source => {
    const catalogs = catalogsByComputer.get(normalizeComputerId(source.key)) ?? [];

    if (source.read === "offline" || source.read === "offline_empty") {
      addedUncounted.push(source.name);
      for (const catalog of catalogs) {
        unavailableLabelFacetKeys.add(sourceCatalogKey(source.key, catalog.profileId));
      }
      return unknownCountSource(source);
    }

    if (source.read !== "ok") {
      if (isSourceScopeDenied(source, catalogs)) {
        const deniedTargets = catalogs.length > 0 ? catalogs : [{ profileId: "", profileName: "" }];
        for (const catalog of deniedTargets) {
          const entry = toFacetEntry(source, catalog, deniedTargets.length);
          unavailableLabelFacetKeys.add(entry.sourceKey);
          deniedLabelFacets.push(entry);
        }
        return unknownCountSource(source, {
          canOperate: false,
          canCreate: false,
          retry: NOOP_RETRY,
        });
      }
      return source;
    }

    if (!active) return source;

    if (isRemoteNoRepoMatch(source, scope) && !isSourceScopeDenied(source, catalogs)) {
      return countedSource(source, emptyFacetsPayload());
    }

    const matchedIndices: number[] = [];
    for (let i = 0; i < specs.length; i++) {
      if (specs[i]!.computerId === source.key) matchedIndices.push(i);
    }
    if (matchedIndices.length === 0) {
      addedUncounted.push(source.name);
      return unknownCountSource(source);
    }

    const profileCount = matchedIndices.length;
    const healthyPayloads: SessionCatalogFacetsPayload[] = [];
    const retryCallbacks: Array<() => void> = [];
    const unavailableProfileNames: string[] = [];
    let deniedCount = 0;

    for (const index of matchedIndices) {
      const spec = specs[index]!;
      const classified = classifyFacetSpec(spec, queries[index]);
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

  const uncountedNames =
    addedUncounted.length > 0
      ? [...new Set([...computerSources.uncountedNames, ...addedUncounted])]
      : computerSources.uncountedNames;

  return {
    ...computerSources,
    sources,
    uncountedNames,
    hasPartialCounts:
      uncountedNames.length > 0 ||
      failedLabelFacets.length > 0 ||
      deniedLabelFacets.length > 0 ||
      unavailableLabelFacetKeys.size > 0,
    failedLabelFacets,
    deniedLabelFacets,
    unavailableLabelFacetKeys,
  };
}
