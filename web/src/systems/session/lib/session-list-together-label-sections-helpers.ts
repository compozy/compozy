import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import type { QueryClient, UseQueryResult } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type { SessionListViewModel } from "../hooks/session-list-view-types";
import { validateSourceGroupedHeadPage } from "./session-catalog-label-contract";
import type { LabeledCatalogGateStore } from "./session-labeled-catalog-gate";
import type { LabeledHeadAcceptanceTarget } from "./session-labeled-head-denial";
import {
  formatSharedGroupTitle,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "./session-labels-model";
import {
  compileLabelReadForSource,
  type CompiledSourceLabelRead,
} from "./session-labels-query-model";
import type { SessionLabelSourceCatalog } from "./session-labels-types";
import { sessionListSortParam } from "./session-list-preferences";
import {
  resolveTogetherLabelBuckets,
  stripSingleSourceLabelParams,
  togetherLabelScopedFilters,
  type TogetherLabelHeadSourceInput,
  type TogetherLabelSectionBucket,
} from "./session-list-together-label-sections";
import { sessionListShelfListsAlone } from "./session-list-shelf";
import { readCachedOfflineThreadsForComputer } from "./session-offline-catalog";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";

export interface TogetherLabelHeadSpec {
  specKey: string;
  source: ComputerSessionsSource;
  catalog: SessionLabelSourceCatalog;
  compiled: CompiledSourceLabelRead;
  filters: SessionListFilters;
  emptyRemoteMatch: boolean;
  enabled: boolean;
}

export interface TogetherLabelHeadFailure {
  id: ComputerId;
  name: string;
  retry: () => void;
  denied?: boolean;
}

function isHeadDenialError(error: unknown): boolean {
  if (!error || typeof error !== "object") return false;
  const candidate = error as { status?: unknown; code?: unknown; labelCode?: unknown };
  if (candidate.status === 403) return true;
  const code = typeof candidate.labelCode === "string" ? candidate.labelCode : candidate.code;
  return (
    code === "session_label_forbidden" ||
    code === "remote_scope_denied" ||
    code === "device_revoked"
  );
}

export function buildTogetherLabelHeadSpecs(input: {
  answeredSources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  view: SessionListViewModel;
  labelSources: SessionLabelSourcesModel | undefined;
  invalid: boolean;
}): TogetherLabelHeadSpec[] {
  const { answeredSources, scope, view, labelSources, invalid } = input;
  const labelView = view.labelView;
  const groupRef = labelView?.groupBy ?? null;
  if (!groupRef || !labelView || !labelSources || invalid) return [];

  const sortParam = sessionListSortParam(view.sort, {
    singlePair: false,
    shelved: view.shelf !== "active",
  });
  const baseFilters = stripSingleSourceLabelParams(view.groupFilters);
  const headSpecs: TogetherLabelHeadSpec[] = [];
  for (const source of answeredSources) {
    const normalizedKey = normalizeComputerId(source.key);
    const catalogs = labelSources.sources.filter(
      item => normalizeComputerId(item.computerId) === normalizedKey
    );
    for (const catalog of catalogs) {
      const compiled = compileLabelReadForSource({
        view: labelView,
        facets: labelSources.facets,
        source: catalog,
        mode: "list",
        useCommonSortOrder: true,
      });
      const scoped = togetherLabelScopedFilters(source, scope, baseFilters, catalog.profileId);
      const headFilters: SessionListFilters = {
        ...scoped.filters,
        ...compiled.params,
        sort: compiled.params.label_sort_group ? "label" : sortParam,
        label_view: "threads",
        limit: 1,
        skip_total: false,
      };
      const enabled =
        source.read === "ok" &&
        catalog.status === "ok" &&
        !compiled.impossible &&
        !compiled.blockedByCatalog &&
        !scoped.emptyRemoteMatch &&
        scope !== null &&
        !sessionListShelfListsAlone(view.shelf);

      headSpecs.push({
        specKey: sourceCatalogKey(source.key, catalog.profileId),
        source,
        catalog,
        compiled,
        filters: headFilters,
        emptyRemoteMatch: scoped.emptyRemoteMatch,
        enabled,
      });
    }
  }
  return headSpecs;
}

export function evaluateTogetherLabelHeadQueries(
  input: {
    sources: readonly ComputerSessionsSource[];
    headSpecs: readonly TogetherLabelHeadSpec[];
    headQueries: readonly UseQueryResult<SessionCatalogPageResponse>[];
    gateStore: LabeledCatalogGateStore | null;
    isHeadDenied: (
      computerId: ComputerId,
      profileId: string,
      filters: SessionListFilters
    ) => boolean;
  },
  locale: Locale
) {
  const { sources, headSpecs, headQueries, gateStore, isHeadDenied } = input;
  const profilesPerComputer = new Map<string, number>();
  for (const spec of headSpecs) {
    const cid = normalizeComputerId(spec.source.key);
    profilesPerComputer.set(cid, (profilesPerComputer.get(cid) ?? 0) + 1);
  }

  const headSummaries: TogetherLabelHeadSourceInput[] = [];
  const eligibleSourceKeys = new Set<string>();
  const failedSpecKeys = new Set<string>();
  const retryableHeadIndices = new Set<number>();
  const failedComputers: TogetherLabelHeadFailure[] = [];
  const failedHeadNames: string[] = [];
  const deniedHeadNames: string[] = [];
  const acceptedHeads: LabeledHeadAcceptanceTarget[] = [];
  let enabledCount = 0;
  let succeededCount = 0;
  let loadingCount = 0;
  let failedCount = 0;

  const recordHeadUnavailable = (
    index: number,
    spec: TogetherLabelHeadSpec,
    refetch: () => Promise<unknown>,
    denied: boolean
  ) => {
    failedCount += 1;
    failedSpecKeys.add(spec.specKey);
    const cid = normalizeComputerId(spec.source.key);
    const multiProfile = (profilesPerComputer.get(cid) ?? 1) > 1;
    const label =
      multiProfile && spec.catalog.profileName
        ? `${spec.source.name} · ${spec.catalog.profileName}`
        : spec.source.name;
    failedHeadNames.push(label);
    if (denied) {
      deniedHeadNames.push(label);
    } else {
      retryableHeadIndices.add(index);
      failedComputers.push({
        id: multiProfile ? `${spec.source.key}:${spec.catalog.profileId}` : spec.source.key,
        name: label,
        retry: () => {
          void refetch();
        },
      });
    }
  };

  for (let index = 0; index < headSpecs.length; index++) {
    const spec = headSpecs[index]!;
    const query = headQueries[index];
    if (spec.compiled.impossible || spec.emptyRemoteMatch) {
      headSummaries.push({
        computerId: spec.source.key,
        computerName: spec.source.name,
        profileId: spec.catalog.profileId,
        profileName: spec.catalog.profileName,
        hasGroup: !spec.compiled.missingGroupingAxis,
        buckets: [],
        missingAxisTotal: 0,
      });
      continue;
    }
    if (spec.source.read === "offline" && spec.catalog.status === "offline") {
      if (isHeadDenied(spec.source.key, spec.catalog.profileId, spec.filters)) {
        recordHeadUnavailable(index, spec, () => Promise.resolve(), true);
        continue;
      }
      if (spec.catalog.revision !== "" && !spec.compiled.blockedByCatalog) {
        eligibleSourceKeys.add(spec.specKey);
      }
      continue;
    }
    if (!spec.enabled) continue;
    enabledCount += 1;
    // A denied profile, selector, or head-403 barrier MUST NOT reuse pre-denial cached head data
    // online (#759, #776, #783), and only consumer-validated post-barrier 200 responses release it.
    const decision =
      gateStore?.evaluateHeadRead(spec.filters, spec.source.key, spec.catalog.profileId) ?? "ok";
    if (decision === "denied") {
      recordHeadUnavailable(index, spec, query?.refetch ?? (() => Promise.resolve()), true);
      continue;
    }
    // A failed, denied, or contract-invalid head MUST NOT reuse stale data, infer zero, or query sections.
    if (query?.isError) {
      recordHeadUnavailable(
        index,
        spec,
        query.refetch,
        decision === "validate_candidate" || isHeadDenialError(query.error)
      );
      continue;
    }
    if (query?.isLoading && !query.data) {
      loadingCount += 1;
      continue;
    }
    if (!query?.data) continue;
    const contractFailure = validateSourceGroupedHeadPage(
      {
        query: spec.filters,
        page: query.data,
        source: spec.catalog,
        sourceGroupId: spec.compiled.sourceGroupId,
        missingGroupingAxis: spec.compiled.missingGroupingAxis,
      },
      locale
    );
    if (contractFailure) {
      recordHeadUnavailable(index, spec, query.refetch, decision !== "ok");
      continue;
    }
    if (decision === "validate_candidate") {
      acceptedHeads.push({
        computerId: spec.source.key,
        profileId: spec.catalog.profileId,
        filters: spec.filters,
      });
    }
    succeededCount += 1;
    eligibleSourceKeys.add(spec.specKey);
    if (spec.compiled.missingGroupingAxis) {
      headSummaries.push({
        computerId: spec.source.key,
        computerName: spec.source.name,
        profileId: spec.catalog.profileId,
        profileName: spec.catalog.profileName,
        hasGroup: false,
        missingAxisTotal: query.data.page.total ?? undefined,
      });
    } else {
      headSummaries.push({
        computerId: spec.source.key,
        computerName: spec.source.name,
        profileId: spec.catalog.profileId,
        profileName: spec.catalog.profileName,
        hasGroup: true,
        buckets: query.data.label_buckets ?? [],
      });
    }
  }

  for (const source of sources) {
    if (source.read !== "failed" && source.read !== "denied") continue;
    if (!failedComputers.some(item => item.id === source.key)) {
      failedComputers.push({
        id: source.key,
        name: source.name,
        retry: source.retry,
        ...(source.read === "denied" ? { denied: true } : {}),
      });
    }
  }

  const connectingComputers: Array<{ id: ComputerId; name: string }> = [];
  for (const source of sources) {
    if (source.read === "connecting") {
      connectingComputers.push({ id: source.key, name: source.name });
    }
  }

  return {
    headSummaries,
    eligibleSourceKeys,
    failedSpecKeys,
    retryableHeadIndices,
    failedComputers,
    failedHeadNames,
    deniedHeadNames,
    acceptedHeads,
    enabledCount,
    succeededCount,
    loadingCount,
    failedCount,
    connectingComputers,
  };
}

export function collectOfflineBucketCounts(options: {
  specs: readonly TogetherLabelHeadSpec[];
  facet: SharedLabelFacet | undefined;
  queryClient: QueryClient | undefined;
  scope: DataScope | null;
  isHeadDenied: (computerId: ComputerId, profileId: string, filters: SessionListFilters) => boolean;
}): Map<string, number> {
  const { specs, facet, queryClient, scope, isHeadDenied } = options;
  const counts = new Map<string, number>();
  if (!queryClient || scope === null) return counts;

  for (const spec of specs) {
    if (
      spec.source.read !== "offline" ||
      spec.catalog.status !== "offline" ||
      spec.catalog.revision === "" ||
      spec.emptyRemoteMatch ||
      spec.compiled.impossible ||
      spec.compiled.blockedByCatalog ||
      isHeadDenied(spec.source.key, spec.catalog.profileId, spec.filters)
    ) {
      continue;
    }
    const { limit: _limit, skip_total: _skip, ...offlineFilters } = spec.filters;
    const cached = readCachedOfflineThreadsForComputer(
      queryClient,
      spec.source.key,
      offlineFilters
    );
    const cachedById = new Map<string, SessionPayload>();
    for (const row of [...cached.sessions, ...cached.ancestors]) {
      if (!cachedById.has(row.id)) cachedById.set(row.id, row);
    }
    const roots = new Map<string, SessionPayload>();
    for (const row of cached.sessions) {
      const rootId = row.label_root_id || row.id;
      const root = cachedById.get(rootId);
      if (root && !roots.has(rootId)) {
        roots.set(rootId, root);
      }
    }
    const sk = spec.specKey;
    const labelToBucketKey = new Map<string, string>();
    if (facet) {
      for (const choice of facet.options) {
        const local = choice.bySource.get(sk);
        if (local) {
          labelToBucketKey.set(
            local.label.id,
            `${choice.anchor.computerId}:${choice.anchor.profileId}:${choice.anchor.id}`
          );
        }
      }
    }
    const localGroupId = spec.compiled.sourceGroupId;
    for (const root of roots.values()) {
      if (spec.compiled.missingGroupingAxis) {
        // Confirmed absent axis on this cached catalog revision: every matched root belongs to No {group}.
        counts.set("none", (counts.get("none") ?? 0) + 1);
        continue;
      }
      if (!localGroupId || !Array.isArray(root.session_labels)) {
        // Unknown membership (`session_labels === undefined`) never matches a bucket or No {group} (_spec.md:225).
        continue;
      }
      const labels = root.session_labels.filter(label => label.group_id === localGroupId);
      if (labels.length === 0) {
        counts.set("none", (counts.get("none") ?? 0) + 1);
        continue;
      }
      for (const assigned of labels) {
        const bucketKey =
          labelToBucketKey.get(assigned.id) ??
          `${normalizeComputerId(spec.source.key)}:${spec.catalog.profileId}:${assigned.id}`;
        counts.set(bucketKey, (counts.get(bucketKey) ?? 0) + 1);
      }
    }
  }
  return counts;
}

export function finalizeTogetherLabelSectionsModel(
  input: {
    groupRef: SessionListViewModel["labelView"] extends infer V
      ? V extends { groupBy: infer G }
        ? G
        : null
      : null;
    facet: SharedLabelFacet | undefined;
    labelSources: SessionLabelSourcesModel | undefined;
    invalidation:
      | ReturnType<SessionLabelSourcesModel["confirmedGroupInvalidation"]>
      | { invalid: false };
    answeredSources: readonly ComputerSessionsSource[];
    sourcesCount: number;
    evaluated: ReturnType<typeof evaluateTogetherLabelHeadQueries>;
    offlineBucketCounts: ReadonlyMap<string, number>;
    headQueries: readonly UseQueryResult<SessionCatalogPageResponse>[];
  },
  locale: Locale
) {
  const {
    groupRef,
    facet,
    labelSources,
    invalidation,
    answeredSources,
    sourcesCount,
    evaluated,
    offlineBucketCounts,
    headQueries,
  } = input;
  const buckets: TogetherLabelSectionBucket[] = resolveTogetherLabelBuckets(
    {
      facet,
      fallbackGroupName: groupRef?.fallbackGroupName,
      sources: evaluated.headSummaries,
      eligibleSourceKeys: evaluated.eligibleSourceKeys,
      offlineBucketCounts,
      multiSource: sourcesCount > 1,
    },
    locale
  );
  const loading =
    Boolean(labelSources?.isLoading && !facet) ||
    (evaluated.enabledCount > 0 &&
      evaluated.loadingCount > 0 &&
      (evaluated.succeededCount === 0 || (buckets.length === 0 && evaluated.failedCount === 0)) &&
      offlineBucketCounts.size === 0);
  const allHeadsFailed =
    evaluated.enabledCount > 0 &&
    evaluated.succeededCount === 0 &&
    evaluated.loadingCount === 0 &&
    evaluated.failedCount > 0 &&
    evaluated.deniedHeadNames.length === 0 &&
    offlineBucketCounts.size === 0;
  const retryAllHeads = () => {
    for (const index of evaluated.retryableHeadIndices) {
      void headQueries[index]?.refetch();
    }
  };
  const groupTitle =
    facet && labelSources
      ? formatSharedGroupTitle(facet, labelSources.facets, locale)
      : (groupRef?.fallbackGroupName ?? m.session_list_labels({}, { locale }));

  return {
    groupRef,
    facet,
    groupTitle,
    invalidation,
    answeredSources,
    buckets,
    eligibleSourceKeys: evaluated.eligibleSourceKeys,
    failedSpecKeys: evaluated.failedSpecKeys,
    failedHeadNames: evaluated.failedHeadNames,
    deniedHeadNames: evaluated.deniedHeadNames,
    loading,
    allHeadsFailed,
    failedComputers: evaluated.failedComputers,
    retryAllHeads,
    connectingComputers: evaluated.connectingComputers,
  };
}
