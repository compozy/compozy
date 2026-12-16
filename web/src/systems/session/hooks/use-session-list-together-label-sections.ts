import { QueryClientContext, useQueries, type QueryClient } from "@tanstack/react-query";
import { useContext } from "react";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { validateSourceGroupedHeadPage } from "../lib/session-catalog-label-contract";
import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import {
  labeledHeadRecoveryQueryOptions,
  type LabeledHeadAcceptanceTarget,
} from "../lib/session-labeled-head-denial";
import {
  findFacetByGroupRef,
  formatSharedGroupTitle,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "../lib/session-labels-model";
import {
  compileLabelReadForSource,
  type CompiledSourceLabelRead,
} from "../lib/session-labels-query-model";
import type { SessionLabelSourceCatalog } from "../lib/session-labels-types";
import { sessionListSortParam } from "../lib/session-list-preferences";
import { readCachedOfflineThreadsForComputer } from "../lib/session-offline-catalog";
import {
  resolveTogetherLabelBuckets,
  stripSingleSourceLabelParams,
  togetherLabelScopedFilters,
  type TogetherLabelHeadSourceInput,
  type TogetherLabelSectionBucket,
} from "../lib/session-list-together-label-sections";
import type { SessionListFilters, SessionPayload } from "../types";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import { useAcceptValidatedLabeledHeads } from "./use-labeled-head-acceptance";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";
import type { SessionListViewModel } from "./session-list-view-types";

interface TogetherLabelHeadSpec {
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

function collectOfflineBucketCounts(options: {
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
      const assigned = root.session_labels.find(label => label.group_id === localGroupId);
      if (!assigned) {
        counts.set("none", (counts.get("none") ?? 0) + 1);
        continue;
      }
      const bucketKey =
        labelToBucketKey.get(assigned.id) ??
        `${normalizeComputerId(spec.source.key)}:${spec.catalog.profileId}:${assigned.id}`;
      counts.set(bucketKey, (counts.get(bucketKey) ?? 0) + 1);
    }
  }
  return counts;
}

/**
 * Plans and reads per-(computer, profile) head bucket queries (`limit: 1`, `skip_total: false`)
 * for Together List label grouping (`#78`, `_spec.md` §Combined reads, `_uiux.md` §E/H).
 */
export function useSessionListTogetherLabelSections({
  sources,
  scope,
  view,
}: {
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  view: SessionListViewModel;
}) {
  const queryClient = useContext(QueryClientContext);
  const labelView = view.labelView;
  const labelSources = view.labelSources;
  const groupRef = labelView?.groupBy ?? null;
  const gateStore = useLabeledCatalogGateStore(queryClient, Boolean(groupRef));
  const isHeadDenied = (computerId: ComputerId, profileId: string, filters: SessionListFilters) =>
    Boolean(gateStore?.isHeadQueryDenied(filters, computerId, profileId));

  const invalidation =
    groupRef && labelSources
      ? labelSources.confirmedGroupInvalidation(groupRef, true)
      : { invalid: false as const };
  const facet =
    groupRef && labelSources ? findFacetByGroupRef(labelSources.facets, groupRef) : undefined;

  const sortParam = sessionListSortParam(view.sort, {
    singlePair: false,
    shelved: view.shelf !== "active",
  });
  const baseFilters = stripSingleSourceLabelParams(view.groupFilters);
  const answeredSources = sources.filter(
    source => source.read === "ok" || source.read === "offline"
  );

  const headSpecs: TogetherLabelHeadSpec[] = [];
  if (groupRef && labelView && labelSources && !invalidation.invalid) {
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
          view.shelf !== "pinned";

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
  }

  const headQueries = useQueries({
    queries: headSpecs.map(spec => ({
      ...sessionCatalogPageQueryOptions(spec.filters, undefined, spec.source.key),
      ...labeledHeadRecoveryQueryOptions(
        isHeadDenied(spec.source.key, spec.catalog.profileId, spec.filters)
      ),
      enabled: spec.enabled,
    })),
  });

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
        decision !== "ok" || isHeadDenialError(query.error)
      );
      continue;
    }
    if (query?.isLoading && !query.data) {
      loadingCount += 1;
      continue;
    }
    if (!query?.data) continue;
    const contractFailure = validateSourceGroupedHeadPage({
      query: spec.filters,
      page: query.data,
      source: spec.catalog,
      sourceGroupId: spec.compiled.sourceGroupId,
      missingGroupingAxis: spec.compiled.missingGroupingAxis,
    });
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

  useAcceptValidatedLabeledHeads(gateStore, acceptedHeads);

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

  const offlineBucketCounts = collectOfflineBucketCounts({
    specs: headSpecs,
    facet,
    queryClient,
    scope,
    isHeadDenied,
  });

  const buckets: TogetherLabelSectionBucket[] = resolveTogetherLabelBuckets({
    facet,
    fallbackGroupName: groupRef?.fallbackGroupName,
    sources: headSummaries,
    eligibleSourceKeys,
    offlineBucketCounts,
    multiSource: sources.length > 1,
  });

  const loading =
    Boolean(labelSources?.isLoading && !facet) ||
    (enabledCount > 0 &&
      loadingCount > 0 &&
      succeededCount === 0 &&
      offlineBucketCounts.size === 0);

  const allHeadsFailed =
    enabledCount > 0 &&
    succeededCount === 0 &&
    loadingCount === 0 &&
    failedCount > 0 &&
    deniedHeadNames.length === 0 &&
    offlineBucketCounts.size === 0;

  const retryAllHeads = () => {
    for (const index of retryableHeadIndices) {
      void headQueries[index]?.refetch();
    }
  };

  const groupTitle =
    facet && labelSources
      ? formatSharedGroupTitle(facet, labelSources.facets)
      : (groupRef?.fallbackGroupName ?? "Labels");

  const connectingComputers: Array<{ id: ComputerId; name: string }> = [];
  useAcceptValidatedLabeledHeads(gateStore, acceptedHeads);

  for (const source of sources) {
    if (source.read === "connecting") {
      connectingComputers.push({ id: source.key, name: source.name });
    }
  }

  return {
    groupRef,
    facet,
    groupTitle,
    invalidation,
    answeredSources,
    buckets,
    eligibleSourceKeys,
    failedSpecKeys,
    failedHeadNames,
    deniedHeadNames,
    loading,
    allHeadsFailed,
    failedComputers,
    retryAllHeads,
    connectingComputers,
  };
}
