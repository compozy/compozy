import { type Locale } from "@compozy/i18n";
import type { QueryClient, UseQueryResult } from "@tanstack/react-query";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import type { LabeledCatalogGateStore } from "./session-labeled-catalog-gate";
import { sourceCatalogKey } from "./session-labels-model";
import {
  compileLabelReadForSource,
  stripLabelQueryParams,
  type LabelSourcesLookup,
} from "./session-labels-query-model";
import type { SessionLabelViewState } from "./session-labels-types";
import { hasActiveLabelFilters } from "./session-labels-view-state";
import type { SessionRowComputerInfo } from "./session-list-computer";
import { computerWorkspaceBadgeIdentity } from "./session-list-computer-filter";
import { computerReadFilters } from "./session-list-filter";
import { sessionListPair } from "./session-list-groups";
import type { SessionListSort } from "./session-list-preferences";
import { mergeTogetherFlatRows, togetherPageTarget } from "./session-list-together";
import { isDeniedLabelReadError } from "./session-list-together-availability";
import { readCachedOfflineRowsForComputer } from "./session-offline-catalog";
import { sessionComputerOf, sessionRowKey } from "./session-row-ref";
import {
  validateTogetherCursorChain,
  type TogetherCursorChainPage,
} from "./session-together-frontier";
import type { UnlabeledCatalogDenialStore } from "./session-unlabeled-catalog-denial";

export interface PinnedSourceSpec {
  specKey: string;
  profileId?: string;
  source: ComputerSessionsSource;
  filters: SessionListFilters;
  skip: boolean;
}

export interface PinnedPageSlot {
  sourceIndex: number;
  specKey: string;
  source: ComputerSessionsSource;
  filters: SessionListFilters;
  cursor: string | undefined;
  skip: boolean;
}

export interface PinnedSpecCursorEntry {
  revision: string | null;
  cursors: readonly string[];
}

function buildSinglePinnedSpec(
  source: ComputerSessionsSource,
  scope: DataScope | null,
  pinnedBase: SessionListFilters,
  localLens: ProfileScopeParams
): PinnedSourceSpec {
  if (source.isLocal) {
    return {
      specKey: source.key,
      source,
      filters: sessionCatalogScopedFilters(scope, pinnedBase, localLens),
      skip: false,
    };
  }
  const remoteBase = computerReadFilters(pinnedBase, false);
  if (scope?.kind === "project") {
    const matched = source.matchedWorkspaceIds ?? [];
    if (matched.length === 0) {
      return {
        specKey: source.key,
        source,
        filters: { ...remoteBase, all_workspaces: true, all_profiles: true },
        skip: true,
      };
    }
    return {
      specKey: source.key,
      source,
      filters: {
        ...remoteBase,
        all_workspaces: true,
        workspace_ids: [...matched],
        all_profiles: true,
      },
      skip: false,
    };
  }
  return {
    specKey: source.key,
    source,
    filters: sessionCatalogScopedFilters(
      scope?.kind === "user" ? scope : { kind: "all" },
      remoteBase,
      { all_profiles: true }
    ),
    skip: false,
  };
}

export function buildPinnedSourceSpecs(
  sources: readonly ComputerSessionsSource[],
  scope: DataScope | null,
  pinnedBase: SessionListFilters,
  localLens: ProfileScopeParams,
  labelView: SessionLabelViewState | undefined,
  labelSources: LabelSourcesLookup | undefined
): PinnedSourceSpec[] {
  const hasLabelFilters = labelView !== undefined && hasActiveLabelFilters(labelView);
  const strippedBase = stripLabelQueryParams(pinnedBase);
  const baseWithInclude: SessionListFilters =
    labelSources?.hasAnySupportedSource || pinnedBase.include_labels
      ? { ...strippedBase, include_labels: true }
      : strippedBase;

  if (!hasLabelFilters) {
    return sources.map(source => buildSinglePinnedSpec(source, scope, baseWithInclude, localLens));
  }
  if (!labelSources) return [];

  const specs: PinnedSourceSpec[] = [];
  for (const source of sources) {
    const catalogs = labelSources.sources.filter(item => item.computerId === source.key);
    for (const catalog of catalogs) {
      if (
        source.isLocal &&
        "profile" in localLens &&
        localLens.profile &&
        catalog.profileId !== localLens.profile
      ) {
        continue;
      }
      const compiled = compileLabelReadForSource({
        view: { ...labelView, sortGroup: null, groupBy: null, columnGroup: null },
        facets: labelSources.facets,
        source: catalog,
        mode: "list",
        useCommonSortOrder: false,
        isPinnedQuery: true,
      });
      if (compiled.impossible || compiled.blockedByCatalog) continue;
      const base = buildSinglePinnedSpec(
        source,
        scope,
        { ...strippedBase, ...compiled.params },
        { profile: catalog.profileId }
      );
      specs.push({
        ...base,
        specKey: sourceCatalogKey(source.key, catalog.profileId),
        profileId: catalog.profileId,
        filters: {
          ...base.filters,
          all_profiles: undefined,
          profile: catalog.profileId,
        },
      });
    }
  }
  return specs;
}

export function buildPinnedPageSlots(
  specs: readonly PinnedSourceSpec[],
  cursorsBySpec: Readonly<Record<string, readonly string[]>>
): PinnedPageSlot[] {
  const slots: PinnedPageSlot[] = [];
  for (let index = 0; index < specs.length; index++) {
    const spec = specs[index]!;
    slots.push({ sourceIndex: index, ...spec, cursor: undefined });
    for (const cursor of cursorsBySpec[spec.specKey] ?? []) {
      slots.push({ sourceIndex: index, ...spec, cursor });
    }
  }
  return slots;
}

export function isPinnedSpecDenied(
  spec: PinnedSourceSpec,
  denialStore: UnlabeledCatalogDenialStore | null,
  labeledGateStore: LabeledCatalogGateStore | null,
  hasLabelFilters: boolean
): boolean {
  return (
    Boolean(denialStore?.isDenied(spec.source.key)) ||
    Boolean(
      hasLabelFilters &&
      labeledGateStore?.getForFilters(spec.filters, spec.source.key)?.kind === "denied"
    )
  );
}

function sameCursorList(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) {
    if (a[i] !== b[i]) return false;
  }
  return true;
}

/**
 * Retains only cursors whose `specKey` is active, not denied, matches its current
 * `label_catalog_revision`, matches the refreshed predecessor cursor chain (`#605`), and whose
 * head page still advertises `has_more` (`#566`).
 */
export function filterValidPinnedCursors(
  specs: readonly PinnedSourceSpec[],
  deniedBySpec: readonly boolean[],
  storedBySpec: Readonly<Record<string, PinnedSpecCursorEntry>>,
  exhaustedHeadSpecs?: ReadonlySet<string>,
  rebuiltCursors?: Readonly<Record<string, readonly string[]>>
): {
  validEntries: Record<string, PinnedSpecCursorEntry>;
  cursorsBySpec: Record<string, readonly string[]>;
  changed: boolean;
} {
  const validEntries: Record<string, PinnedSpecCursorEntry> = {};
  const cursorsBySpec: Record<string, readonly string[]> = {};
  const specKeys = new Set<string>();
  let changed = false;

  for (let index = 0; index < specs.length; index++) {
    const spec = specs[index]!;
    specKeys.add(spec.specKey);
    const saved = storedBySpec[spec.specKey];
    if (!saved) continue;
    const revision = spec.filters.label_catalog_revision ?? null;
    if (
      deniedBySpec[index] ||
      saved.revision !== revision ||
      exhaustedHeadSpecs?.has(spec.specKey) ||
      saved.cursors.length === 0
    ) {
      changed = true;
      continue;
    }
    const rebuilt = rebuiltCursors?.[spec.specKey];
    if (rebuilt !== undefined) {
      if (rebuilt.length === 0) {
        changed = true;
        continue;
      }
      if (!sameCursorList(saved.cursors, rebuilt)) {
        const nextEntry: PinnedSpecCursorEntry = { revision, cursors: [...rebuilt] };
        validEntries[spec.specKey] = nextEntry;
        cursorsBySpec[spec.specKey] = nextEntry.cursors;
        changed = true;
        continue;
      }
    }
    validEntries[spec.specKey] = saved;
    cursorsBySpec[spec.specKey] = saved.cursors;
  }

  for (const key of Object.keys(storedBySpec)) {
    if (!specKeys.has(key)) changed = true;
  }

  return { validEntries, cursorsBySpec, changed };
}

export function aggregatePinnedEntries(
  input: {
    specs: readonly PinnedSourceSpec[];
    slots: readonly PinnedPageSlot[];
    queries: readonly UseQueryResult<SessionCatalogPageResponse>[];
    queryClient: QueryClient;
    sort: SessionListSort;
    deniedBySpec: readonly boolean[];
    hasLabelFilters?: boolean;
  },
  locale: Locale
) {
  const { specs, slots, queries, queryClient, sort, deniedBySpec, hasLabelFilters = false } = input;
  const computerBySessionId = new Map<string, SessionRowComputerInfo>();
  const namesByComputer = new Map<ComputerId, ReadonlyMap<string, string>>();
  const bySource = specs.map(spec => ({
    sourceKey: spec.specKey,
    ...(spec.profileId !== undefined ? { profileId: spec.profileId } : {}),
    source: spec.source,
    sessions: [] as SessionPayload[],
    seen: new Set<string>(),
    hasMore: false,
    nextCursor: null as string | null,
    skip: spec.skip,
  }));

  const effectiveDenied = [...deniedBySpec];
  const exhaustedHeadSpecs = new Set<string>();
  const slotsBySource: Array<
    Array<{ slot: PinnedPageSlot; query: UseQueryResult<SessionCatalogPageResponse> | undefined }>
  > = specs.map(() => []);
  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    const query = queries[index];
    slotsBySource[slot.sourceIndex]!.push({ slot, query });
    if (query?.isError && isDeniedLabelReadError(query.error)) {
      effectiveDenied[slot.sourceIndex] = true;
    }
    if (slot.cursor === undefined && query?.data && !query.data.page.has_more) {
      exhaustedHeadSpecs.add(slot.specKey);
    }
  }

  let loading = false;
  let paging = false;
  let allFailed = specs.length > 0;
  let anyFailed = false;
  const anyDenied = effectiveDenied.some(Boolean);
  const rebuiltCursors: Record<string, readonly string[]> = {};

  if (hasLabelFilters) {
    for (let sourceIndex = 0; sourceIndex < specs.length; sourceIndex++) {
      const spec = specs[sourceIndex]!;
      const bucket = bySource[sourceIndex]!;
      const bucketSlots = slotsBySource[sourceIndex]!;
      if (spec.skip || effectiveDenied[sourceIndex] || spec.source.read === "offline") {
        allFailed = false;
        continue;
      }
      const chainPages: TogetherCursorChainPage[] = bucketSlots.map(({ slot, query }) => {
        const page = query?.isError ? undefined : query?.data;
        const settled = Boolean(page);
        return {
          cursor: slot.cursor,
          settled,
          hasMore: settled ? Boolean(page!.page.has_more && page!.page.next_cursor) : false,
          nextCursor: settled ? page!.page.next_cursor?.trim() || null : null,
        };
      });
      const chain = validateTogetherCursorChain(chainPages);
      for (let i = 0; i < chain.validPageCount; i++) {
        const page = bucketSlots[i]!.query!.data!;
        allFailed = false;
        for (const session of page.sessions) {
          if (bucket.seen.has(session.id)) continue;
          bucket.seen.add(session.id);
          bucket.sessions.push(session);
        }
        bucket.hasMore = Boolean(page.page.has_more && page.page.next_cursor);
        bucket.nextCursor = page.page.next_cursor?.trim() || null;
      }
      if (chain.mismatched) {
        rebuiltCursors[spec.specKey] = chain.nextCursors;
        if (chain.nextCursors.length > 0) paging = true;
      } else {
        const tail = bucketSlots[chain.validPageCount];
        if (tail) {
          if (tail.query?.isLoading) {
            if (tail.slot.cursor) paging = true;
            else loading = true;
          }
          if (tail.query?.isError) anyFailed = true;
          else allFailed = false;
        }
      }
    }
  } else {
    for (let index = 0; index < slots.length; index++) {
      const slot = slots[index]!;
      const bucket = bySource[slot.sourceIndex]!;
      const query = queries[index];
      if (slot.skip || effectiveDenied[slot.sourceIndex]) {
        allFailed = false;
        continue;
      }
      if (slot.source.read === "offline") {
        allFailed = false;
        continue;
      }
      if (query?.isLoading) {
        if (slot.cursor) paging = true;
        else loading = true;
      }
      if (query?.isError) anyFailed = true;
      else allFailed = false;
      const page = query?.data;
      if (!page) continue;
      for (const session of page.sessions) {
        if (bucket.seen.has(session.id)) continue;
        bucket.seen.add(session.id);
        bucket.sessions.push(session);
      }
      bucket.hasMore = page.page.has_more;
      bucket.nextCursor = page.page.next_cursor ?? null;
    }
  }

  for (const [index, bucket] of bySource.entries()) {
    namesByComputer.set(
      bucket.source.key,
      new Map(bucket.source.workspaces.map(workspace => [workspace.id, workspace.name]))
    );
    if (!effectiveDenied[index] && bucket.source.read === "offline" && !bucket.skip) {
      const offlinePins = readCachedOfflineRowsForComputer(
        queryClient,
        bucket.source.key,
        specs[index]!.filters
      );
      bucket.sessions.push(...offlinePins);
    }
    if (!bucket.source.isLocal) {
      const info: SessionRowComputerInfo = {
        id: bucket.source.key,
        name: bucket.source.name,
        platform: bucket.source.computer.platform,
        iconKind: bucket.source.computer.iconKind,
        offline: bucket.source.read === "offline",
        canOperate: bucket.source.canOperate,
      };
      for (const session of bucket.sessions) {
        computerBySessionId.set(
          sessionRowKey({ computerId: bucket.source.key, sessionId: session.id }),
          info
        );
      }
    }
  }

  const page = bySource.length > 1 ? mergeTogetherFlatRows(bySource, sort, locale) : null;
  const sessions = page ? page.rows.map(row => row.session) : (bySource[0]?.sessions ?? []);
  const nextToLoad = page ? page.next : togetherPageTarget(bySource[0]);

  return {
    sessions,
    loading,
    paging,
    failed: allFailed && sessions.length === 0,
    anyFailed,
    anyDenied,
    deniedBySpec: effectiveDenied,
    exhaustedHeadSpecs,
    rebuiltCursors,
    more: nextToLoad !== null,
    nextToLoad,
    computerBySessionId,
    namesByComputer,
  };
}

export function pinnedBadgeResolver(
  namesByComputer: ReadonlyMap<ComputerId, ReadonlyMap<string, string>>,
  locale: Locale
) {
  return (session: SessionPayload) => {
    const computerId = sessionComputerOf(session);
    const names = namesByComputer.get(computerId) ?? new Map<string, string>();
    return computerWorkspaceBadgeIdentity(session.workspace_id, names, locale, {
      isRemote: isRemoteComputerId(computerId),
    });
  };
}

export function answeredPinnedSources(sources: readonly ComputerSessionsSource[], active: boolean) {
  return active ? sources.filter(source => source.read === "ok" || source.read === "offline") : [];
}

export function pinnedReorderAvailable(
  result: ReturnType<typeof aggregatePinnedEntries>,
  filters: SessionListFilters
) {
  return (
    !result.more &&
    !result.anyFailed &&
    !result.anyDenied &&
    !result.loading &&
    !filters.q?.trim() &&
    !filters.worktree
  );
}

export function pinnedReorderPair(
  sources: readonly ComputerSessionsSource[],
  scope: DataScope | null,
  lens: ProfileScopeParams
) {
  const source = sources.length === 1 ? sources[0] : undefined;
  if (!source?.canOperate || source.read !== "ok") return null;
  if (source.isLocal) return sessionListPair(scope, lens, source.key);
  const [owner] = source.profiles ?? [];
  if (source.profiles?.length !== 1 || !owner || owner.archived) return null;
  if (scope?.kind === "user") return sessionListPair(scope, { profile: owner.name }, source.key);
  const [workspaceId] = source.matchedWorkspaceIds ?? [];
  if (scope?.kind !== "project" || source.matchedWorkspaceIds?.length !== 1 || !workspaceId)
    return null;
  return sessionListPair({ kind: "project", workspaceId }, { profile: owner.name }, source.key);
}
