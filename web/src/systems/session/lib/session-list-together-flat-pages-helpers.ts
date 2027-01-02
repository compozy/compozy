import { type Locale } from "@compozy/i18n";
import type { UseQueryResult } from "@tanstack/react-query";

import { normalizeComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { TogetherLabelBucketTarget } from "../hooks/use-session-list-together-flat-pages";
import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import {
  labeledCatalogPageHeadHash,
  type LabeledCatalogGateEntry,
  type LabeledCatalogGateStore,
} from "./session-labeled-catalog-gate";
import { sourceCatalogKey, type SharedLabelFacet } from "./session-labels-model";
import { compileLabelReadForSource } from "./session-labels-query-model";
import type { SessionLabelViewState } from "./session-labels-types";
import type { SessionListSort } from "./session-list-preferences";
import {
  buildTogetherComputerFilters,
  includeTogetherAncestors,
  mergeTogetherFlatRows,
  mergeTogetherThreadUnits,
} from "./session-list-together";
import {
  isDeniedLabelReadError,
  isFailedTogetherLabelSlot,
  mergeTogetherLabelRows,
  mergeTogetherLabelThreads,
  type TogetherLabelSpecFailure,
} from "./session-list-together-labels";
import { sessionListWireLabelView } from "./session-list-query";
import type {
  buildTogetherFlatPages,
  TogetherFlatPageSlot,
  TogetherFlatSourceSpec,
} from "./session-list-together-pages";
import type { UnlabeledCatalogDenialStore } from "./session-unlabeled-catalog-denial";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";

export function buildTogetherFlatQuerySpecs(input: {
  hasLabelConstraints: boolean;
  answeredSources: readonly ComputerSessionsSource[];
  labelSources: SessionLabelSourcesModel | undefined;
  labelView: SessionLabelViewState | undefined;
  labelBucket: TogetherLabelBucketTarget | undefined;
  scope: DataScope | null;
  baseFilters: SessionListFilters;
  sortParam: SessionListFilters["sort"];
  profileParams: ProfileScopeParams;
}): TogetherFlatSourceSpec[] {
  const {
    hasLabelConstraints,
    answeredSources,
    labelSources,
    labelView,
    labelBucket,
    scope,
    baseFilters,
    sortParam,
    profileParams,
  } = input;
  if (!hasLabelConstraints || !labelSources || !labelView) {
    return answeredSources.map(source => ({
      specKey: source.key,
      source,
      ...buildTogetherComputerFilters(source, scope, baseFilters, profileParams),
    }));
  }
  return answeredSources.flatMap(source => {
    const sourceId = normalizeComputerId(source.key);
    const catalogs = labelSources.sources.filter(
      item => normalizeComputerId(item.computerId) === sourceId
    );
    const specs: TogetherFlatSourceSpec[] = [];
    for (const catalog of catalogs) {
      const sk = sourceCatalogKey(source.key, catalog.profileId);
      let bucketId: string | null | undefined;
      if (labelBucket) {
        if (labelBucket.isMissing) {
          bucketId = null;
        } else {
          const sourceLabelId = labelBucket.labelIdBySource.get(sk);
          if (!sourceLabelId) continue;
          bucketId = sourceLabelId;
        }
      }
      const compiled = compileLabelReadForSource({
        view: labelView,
        facets: labelSources.facets,
        source: catalog,
        mode: "list",
        useCommonSortOrder: true,
        ...(bucketId !== undefined ? { bucketId } : {}),
      });
      if (compiled.impossible || compiled.blockedByCatalog) continue;
      const base = buildTogetherComputerFilters(source, scope, baseFilters, {
        profile: catalog.profileId,
      });
      const mergedFilters: SessionListFilters = {
        ...base.filters,
        all_profiles: undefined,
        profile: catalog.profileId || undefined,
        ...compiled.params,
        sort: compiled.params.label_sort_group ? "label" : sortParam,
        ...(labelBucket ? { skip_total: false } : {}),
      };
      specs.push({
        specKey: sk,
        profileId: catalog.profileId,
        source,
        filters: mergedFilters,
        emptyRemoteMatch: base.emptyRemoteMatch,
        labelCatalog: catalog,
      });
    }
    return specs;
  });
}

export function buildTogetherFlatGateState(input: {
  hasLabelConstraints: boolean;
  gateStore: LabeledCatalogGateStore | null;
  scope: DataScope | null;
  querySpecs: readonly TogetherFlatSourceSpec[];
  extraCursors: Record<string, string[]>;
}) {
  const { hasLabelConstraints, gateStore, scope, querySpecs, extraCursors } = input;
  const gateBySpec = new Map<string, { headHash: string; entry: LabeledCatalogGateEntry | null }>();
  const offlineDeniedSpecs = new Set<string>();
  if (hasLabelConstraints && gateStore && scope !== null) {
    for (const spec of querySpecs) {
      if (spec.emptyRemoteMatch) continue;
      if (spec.source.read === "offline") {
        if (gateStore.isDeniedForOfflineFallback(spec.filters, spec.source.key)) {
          offlineDeniedSpecs.add(spec.specKey);
        }
        continue;
      }
      if (spec.source.read !== "ok") continue;
      const headHash = labeledCatalogPageHeadHash(spec.filters, spec.source.key);
      if (headHash) {
        gateBySpec.set(spec.specKey, {
          headHash,
          entry: gateStore.getForFilters(spec.filters, spec.source.key),
        });
      }
    }
  }

  const unblockedCursors: Record<string, string[]> = {};
  for (const [specKey, cursors] of Object.entries(extraCursors)) {
    if (gateBySpec.get(specKey)?.entry == null) {
      unblockedCursors[specKey] = cursors;
    }
  }
  return { gateBySpec, offlineDeniedSpecs, unblockedCursors };
}

export function evaluateTogetherFlatActiveFailed(
  input: {
    scope: DataScope | null;
    enabled: boolean;
    hasLabelConstraints: boolean;
    sources: readonly ComputerSessionsSource[];
    querySpecs: readonly TogetherFlatSourceSpec[];
    slots: readonly TogetherFlatPageSlot[];
    queries: readonly UseQueryResult<SessionCatalogPageResponse>[];
    gateBySpec: ReadonlyMap<string, { headHash: string; entry: LabeledCatalogGateEntry | null }>;
    offlineDeniedSpecs: ReadonlySet<string>;
    unlabeledDenialStore: UnlabeledCatalogDenialStore | null;
  },
  locale: Locale
): Record<string, TogetherLabelSpecFailure> {
  const {
    scope,
    enabled,
    hasLabelConstraints,
    sources,
    querySpecs,
    slots,
    queries,
    gateBySpec,
    offlineDeniedSpecs,
    unlabeledDenialStore,
  } = input;
  const activeFailed: Record<string, TogetherLabelSpecFailure> = {};
  if (scope === null) return activeFailed;

  if (hasLabelConstraints) {
    for (const specKey of offlineDeniedSpecs) {
      activeFailed[specKey] = { kind: "denied" };
    }
    for (const [specKey, gate] of gateBySpec) {
      if (gate.entry) {
        activeFailed[specKey] = { kind: gate.entry.kind === "denied" ? "denied" : "error" };
      }
    }
    for (let index = 0; index < slots.length; index++) {
      const slot = slots[index]!;
      const query = queries[index];
      if (slot.source.read !== "ok" || slot.emptyRemoteMatch) continue;
      if (slot.specKey in activeFailed) continue;
      if (!enabled && !query?.isError) continue;
      if (!isFailedTogetherLabelSlot(slot.filters, query, locale)) continue;
      activeFailed[slot.specKey] = {
        kind: isDeniedLabelReadError(query?.error) ? "denied" : "error",
      };
    }
    return activeFailed;
  }

  if (!enabled) return activeFailed;
  // _spec.md:225 & _uiux.md:80: access denial (403) on any page immediately purges cached data
  // and keeps that source denied without Retry across 503 polls and offline transitions until
  // a genuine post-403 authorized 200 head settles.
  const emptyRemoteSources = new Set<string>();
  for (const spec of querySpecs) {
    if (spec.emptyRemoteMatch) emptyRemoteSources.add(spec.source.key);
  }
  for (const source of sources) {
    if (emptyRemoteSources.has(source.key)) continue;
    if (source.read === "denied" || unlabeledDenialStore?.isDenied(source.key)) {
      activeFailed[source.key] = { kind: "denied" };
    }
  }
  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    const query = queries[index];
    if (slot.source.read !== "ok" || slot.emptyRemoteMatch) continue;
    if (query?.isError && isDeniedLabelReadError(query.error)) {
      activeFailed[slot.specKey] = { kind: "denied" };
    }
  }
  return activeFailed;
}

export function computeNextTogetherCursors(input: {
  sameKey: boolean;
  extraCursors: Record<string, string[]>;
  activeFailed: Record<string, TogetherLabelSpecFailure>;
  hasLabelConstraints: boolean;
  rebuiltCursors: Record<string, string[]>;
}): Record<string, string[]> | null {
  const { sameKey, extraCursors, activeFailed, hasLabelConstraints, rebuiltCursors } = input;
  if (!sameKey) return null;
  let nextBySource: Record<string, string[]> | null = null;
  for (const specKey of Object.keys(extraCursors)) {
    const failure = activeFailed[specKey];
    if (!failure) continue;
    if (!hasLabelConstraints && failure.kind !== "denied") continue;
    nextBySource ??= { ...extraCursors };
    delete nextBySource[specKey];
  }
  if (hasLabelConstraints) {
    for (const [specKey, nextCursors] of Object.entries(rebuiltCursors)) {
      if (specKey in activeFailed) continue;
      const current = (nextBySource ?? extraCursors)[specKey] ?? [];
      if (
        current.length !== nextCursors.length ||
        current.some((cursor, idx) => cursor !== nextCursors[idx])
      ) {
        nextBySource ??= { ...extraCursors };
        if (nextCursors.length === 0) delete nextBySource[specKey];
        else nextBySource[specKey] = nextCursors;
      }
    }
  }
  return nextBySource;
}

export function mergeTogetherFlatSelection(
  input: {
    hasLabelConstraints: boolean;
    frontiersKnown: boolean;
    sortGroup: SessionLabelViewState["sortGroup"] | undefined;
    entries: ReturnType<typeof buildTogetherFlatPages>["entries"];
    labelSortFacet: SharedLabelFacet | undefined;
    querySpecs: readonly TogetherFlatSourceSpec[];
    sort: SessionListSort;
  },
  locale: Locale
) {
  const {
    hasLabelConstraints,
    frontiersKnown,
    sortGroup,
    entries,
    labelSortFacet,
    querySpecs,
    sort,
  } = input;
  if (hasLabelConstraints && !frontiersKnown) return { rows: [], next: null };
  if (hasLabelConstraints) {
    if (sortGroup) {
      return mergeTogetherLabelThreads(entries, {
        facet: labelSortFacet,
        sourceOrder: querySpecs.map(spec => spec.specKey),
      });
    }
    // A read the daemon pages by row (a Pinned label read: `pinned=only` refuses threads) merges
    // row by row in the daemon's label-row order (activity time first under Last activity); the
    // wire view decides, as it does for the request and its check.
    const rowPaged =
      querySpecs.length > 0 &&
      querySpecs.every(spec => sessionListWireLabelView(spec.filters) !== "threads");
    if (!rowPaged) return mergeTogetherThreadUnits(entries, sort, locale);
    // An offline page holds a matching pin's nonmatching parent as a cached ancestor, and a
    // matching parent the shared frontier deferred is still the parent of an emitted child; both
    // stay as context, since the subagent context cannot read them from an offline computer.
    const page = mergeTogetherLabelRows(entries, sort, locale);
    const emitted = new Set(page.rows.map(row => row.session));
    const deferred = entries.flatMap(entry =>
      entry.sessions.flatMap(session =>
        emitted.has(session)
          ? []
          : [
              {
                session,
                computerId: entry.source.key,
                computerName: entry.source.name,
                offline: entry.source.read === "offline",
              },
            ]
      )
    );
    const keyed = [...page.rows, ...deferred].map(row => ({ row }));
    return { ...page, rows: includeTogetherAncestors(entries, page.rows, keyed) };
  }
  return mergeTogetherFlatRows(entries, sort, locale);
}
