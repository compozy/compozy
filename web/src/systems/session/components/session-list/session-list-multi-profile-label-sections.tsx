import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { Ban, TriangleAlert } from "@compozy/ui/icons";
import { useContext } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { useLabeledCatalogGateStore } from "../../hooks/use-labeled-catalog-gate";
import { useAcceptValidatedLabeledHeads } from "../../hooks/use-labeled-head-acceptance";
import { isDeniedLabelQueryError } from "../../hooks/use-multi-profile-cursor-pages";
import { scopedCatalogFilters } from "../../hooks/use-session-catalog";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import {
  computerProfileCatalogs,
  useMultiProfileLabelCatalog,
  type MultiProfileLabelSourceIssue,
} from "../../hooks/use-session-list-multi-profile-labels";
import { validateSourceGroupedHeadPage } from "../../lib/session-catalog-label-contract";
import { sessionCatalogPageQueryOptions } from "../../lib/session-catalog-options";
import {
  labeledHeadRecoveryQueryOptions,
  type LabeledHeadAcceptanceTarget,
} from "../../lib/session-labeled-head-denial";
import {
  buildSharedLabelFacets,
  findFacetByGroupRef,
  formatSharedGroupTitle,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "../../lib/session-labels-model";
import { compileLabelReadForSource } from "../../lib/session-labels-query-model";
import { stripLabelQueryParams } from "../../lib/session-labels-target-query";
import type { SessionLabelRef, SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import { sessionLabelFoldKey } from "../../lib/session-labels-view-state";
import {
  aggregateMultiProfileLabelBuckets,
  buildOfflineGroupedLabelBuckets,
  missingGroupDisplayName,
  type LabelBucketSpec,
  type MultiProfileHeadEntry,
} from "../../lib/session-list-label-buckets";
import { sessionListHasPinnedRows } from "../../lib/session-list-pinned";
import { sessionListSortParam } from "../../lib/session-list-preferences";
import { readCachedOfflineLabelMatchesForComputer } from "../../lib/session-offline-catalog";
import type { SessionCatalogPageResponse, SessionListFilters } from "../../types";
import type { SessionListSingleBodyProps } from "./session-list-body";
import { SessionListComputerNote } from "./session-list-computer-note";
import { GroupLoadFailure } from "./session-list-group-note";
import {
  OfflineLabelSectionList,
  SessionListLabelSectionFrame,
} from "./session-list-label-section-frame";
import { SessionListSkeleton } from "./session-list-skeleton";

function MultiProfileLabelSection({
  bucket,
  groupRef,
  dataScope,
  computerId,
  labelSources,
  props,
}: {
  bucket: LabelBucketSpec;
  groupRef: SessionLabelRef;
  dataScope: DataScope | null;
  computerId: ComputerId;
  labelSources: SessionLabelSourcesModel;
  props: SessionListSingleBodyProps;
}) {
  const { view } = props;
  const foldKey = sessionLabelFoldKey("list", groupRef, bucket.foldBucketId);
  const collapsed = view.labelView?.folds[foldKey] === true;

  const catalog = useMultiProfileLabelCatalog({
    scope: dataScope,
    computerId,
    matchedWorkspaceIds: view.matchedWorkspaceIds,
    baseFilters: view.groupFilters,
    sort: view.sort,
    shelf: view.shelf,
    labelView: view.labelView,
    labelSources,
    enabled: !collapsed,
    bucketIdBySource: bucket.bucketIdBySource,
    skipTotal: false,
  });

  return (
    <SessionListLabelSectionFrame
      bucket={bucket}
      foldKey={foldKey}
      collapsed={collapsed}
      catalog={catalog}
      healthyTotal={catalog.healthyTotal}
      partialTotal={catalog.partialTotal}
      failedProfiles={catalog.failedProfiles}
      deniedProfiles={catalog.deniedProfiles}
      unavailableSpecKeys={catalog.unavailableSpecKeys}
      props={props}
    />
  );
}

interface MultiProfileHeadSpec {
  sk: string;
  src: SessionLabelSourceCatalog;
  sourceGroupId: string | null;
  missingGroupingAxis: boolean;
  filters: SessionListFilters;
}

function evaluateMultiProfileHeadQueries(input: {
  isOffline: boolean;
  computerId: ComputerId;
  headSpecs: readonly MultiProfileHeadSpec[];
  queries: readonly {
    isLoading: boolean;
    isError: boolean;
    error: unknown;
    data: SessionCatalogPageResponse | undefined;
  }[];
  gateStore: ReturnType<typeof useLabeledCatalogGateStore>;
}) {
  const { isOffline, computerId, headSpecs, queries, gateStore } = input;
  const healthyEntries: MultiProfileHeadEntry[] = [];
  const failedHeadProfiles: MultiProfileLabelSourceIssue[] = [];
  const deniedHeadProfiles: MultiProfileLabelSourceIssue[] = [];
  const acceptedHeads: LabeledHeadAcceptanceTarget[] = [];
  const retryableQueryIndices: number[] = [];
  let anyLoading = false;
  if (!isOffline) {
    headSpecs.forEach((spec, index) => {
      const q = queries[index]!;
      const issue: MultiProfileLabelSourceIssue = {
        id: spec.src.profileId,
        specKey: spec.sk,
        name: spec.src.profileName,
      };
      const decision =
        gateStore?.evaluateHeadRead(spec.filters, computerId, spec.src.profileId) ?? "ok";
      if (decision === "denied") {
        deniedHeadProfiles.push(issue);
        return;
      }
      if (q.isLoading) anyLoading = true;
      if (q.isError) {
        if (decision !== "ok" || isDeniedLabelQueryError(q.error)) {
          deniedHeadProfiles.push(issue);
        } else {
          failedHeadProfiles.push(issue);
          retryableQueryIndices.push(index);
        }
        return;
      }
      if (q.data) {
        const contractFailure = validateSourceGroupedHeadPage({
          query: spec.filters,
          page: q.data,
          source: spec.src,
          sourceGroupId: spec.sourceGroupId,
          missingGroupingAxis: spec.missingGroupingAxis,
        });
        if (contractFailure) {
          if (decision !== "ok") {
            deniedHeadProfiles.push(issue);
          } else {
            failedHeadProfiles.push(issue);
            retryableQueryIndices.push(index);
          }
          return;
        }
        if (decision === "validate_candidate") {
          acceptedHeads.push({ computerId, profileId: spec.src.profileId, filters: spec.filters });
        }
        healthyEntries.push({
          sourceKey: spec.sk,
          missingGroupingAxis: spec.missingGroupingAxis,
          response: q.data,
        });
      }
    });
  }
  return {
    healthyEntries,
    failedHeadProfiles,
    deniedHeadProfiles,
    acceptedHeads,
    retryableQueryIndices,
    anyLoading,
  };
}

/**
 * Multi-profile label sections for one computer (`All profiles` or scoped remote with >= 2
 * profiles): runs one `limit=1` head query per eligible `{ profile }`, aggregates exact bucket
 * counts (rolling missing-axis profiles into `No {group}`), and pages each expanded section
 * per-profile without ever sending `all_profiles=true`.
 */
export function MultiProfileLabelSectionsBody({
  props,
  dataScope,
  computerId,
  groupRef,
  labelSources,
  facet,
  containerClass,
}: {
  props: SessionListSingleBodyProps;
  dataScope: DataScope | null;
  computerId: ComputerId;
  groupRef: SessionLabelRef;
  labelSources: SessionLabelSourcesModel;
  facet: SharedLabelFacet | undefined;
  containerClass: string;
}) {
  const { view, pinnedSection, embedded = false, testIdPrefix } = props;
  const queryClient = useContext(QueryClientContext);
  const catalogs = computerProfileCatalogs(labelSources, computerId);
  const isOffline = catalogs.length > 0 && catalogs.every(src => src.status === "offline");
  const computerFacets = buildSharedLabelFacets(catalogs);
  const computerFacet =
    findFacetByGroupRef(computerFacets, groupRef) ??
    (facet?.group && !facet.ambiguousOnComputer
      ? computerFacets.find(
          f =>
            !f.ambiguousOnComputer &&
            f.group?.name_key === facet.group?.name_key &&
            f.group?.mode === facet.group?.mode
        )
      : undefined);
  const stripped = stripLabelQueryParams(view.groupFilters);
  const fallbackSort = sessionListSortParam(view.sort, {
    singlePair: false,
    shelved: view.shelf !== "active",
  });
  const gateStore = useLabeledCatalogGateStore(queryClient, true);

  const buildHeadSpec = (src: (typeof catalogs)[number]) => {
    if (!view.labelView) return null;
    const compiled = compileLabelReadForSource({
      view: { ...view.labelView, columnGroup: null },
      facets: labelSources.facets,
      source: src,
      mode: "list",
      useCommonSortOrder: false,
      isPinnedQuery: false,
    });
    if (compiled.impossible || compiled.blockedByCatalog) return null;
    const { scoped, emptyRemoteMatch } = scopedCatalogFilters(
      dataScope,
      {
        ...stripped,
        ...compiled.params,
        sort: compiled.params.label_sort_group ? "label" : fallbackSort,
        label_view: "threads",
        limit: 1,
        skip_total: false,
      },
      { profile: src.profileId },
      computerId,
      view.matchedWorkspaceIds
    );
    if (emptyRemoteMatch || dataScope === null) return null;
    return {
      sk: sourceCatalogKey(computerId, src.profileId),
      src,
      sourceGroupId: compiled.sourceGroupId,
      missingGroupingAxis: compiled.missingGroupingAxis,
      filters: scoped,
    };
  };

  const headSpecs = isOffline
    ? []
    : catalogs.flatMap(src => {
        if (src.status !== "ok") return [];
        const spec = buildHeadSpec(src);
        return spec ? [spec] : [];
      });

  const queries = useQueries({
    queries: headSpecs.map(spec => ({
      ...sessionCatalogPageQueryOptions(spec.filters, undefined, computerId),
      ...labeledHeadRecoveryQueryOptions(
        Boolean(gateStore?.isHeadQueryDenied(spec.filters, computerId, spec.src.profileId))
      ),
      enabled: !isOffline && dataScope !== null,
    })),
  });

  const {
    healthyEntries,
    failedHeadProfiles,
    deniedHeadProfiles,
    acceptedHeads,
    retryableQueryIndices,
    anyLoading,
  } = evaluateMultiProfileHeadQueries({
    isOffline,
    computerId,
    headSpecs,
    queries,
    gateStore,
  });
  useAcceptValidatedLabeledHeads(gateStore, acceptedHeads);

  const groupTitle = facet
    ? formatSharedGroupTitle(facet, labelSources.facets)
    : missingGroupDisplayName(facet, groupRef);

  if (isOffline) {
    const offlineDeniedProfiles: MultiProfileLabelSourceIssue[] = [];
    const offlineDeniedKeys = new Set<string>();
    for (const src of catalogs) {
      const spec = buildHeadSpec(src);
      const denied = spec
        ? Boolean(gateStore?.isHeadQueryDenied(spec.filters, computerId, src.profileId))
        : Boolean(gateStore?.isHeadDenied(computerId, src.profileId));
      if (denied) {
        const sk = sourceCatalogKey(computerId, src.profileId);
        offlineDeniedKeys.add(sk);
        offlineDeniedProfiles.push({ id: src.profileId, specKey: sk, name: src.profileName });
      }
    }
    const matched = readCachedOfflineLabelMatchesForComputer({
      queryClient,
      computerId,
      scope: dataScope,
      matchedWorkspaceIds: view.matchedWorkspaceIds,
      baseFilters: view.groupFilters,
      labelView: view.labelView,
      labelSources,
      mode: "list",
    });
    const offlineBuckets = buildOfflineGroupedLabelBuckets({
      computerFacet,
      fallbackFacet: facet,
      groupRef,
      byProfile: matched.byProfile.filter(entry => !offlineDeniedKeys.has(entry.sourceKey)),
    });
    return (
      <>
        {offlineDeniedProfiles.length > 0 ? (
          <SessionListComputerNote
            icon={Ban}
            testId={`${testIdPrefix}-label-groups-denied`}
            tone="warning"
          >
            Access to sessions in {offlineDeniedProfiles.map(item => item.name).join(", ")} was
            denied.
          </SessionListComputerNote>
        ) : null}
        <OfflineLabelSectionList
          offlineBuckets={offlineBuckets}
          groupRef={groupRef}
          groupTitle={groupTitle}
          containerClass={containerClass}
          facet={facet}
          props={props}
        />
      </>
    );
  }

  const hasLoadingCatalog = catalogs.some(src => src.status === "loading");
  if (
    (anyLoading || (headSpecs.length === 0 && hasLoadingCatalog)) &&
    healthyEntries.length === 0
  ) {
    return (
      <div className={containerClass}>
        {pinnedSection}
        <SessionListSkeleton />
      </div>
    );
  }

  const retryFailed = () => {
    for (const idx of retryableQueryIndices) {
      void queries[idx]?.refetch();
    }
  };

  const anyRetryableFailed = failedHeadProfiles.length > 0;
  const anyDenied = deniedHeadProfiles.length > 0;

  if (anyRetryableFailed && !anyDenied && healthyEntries.length === 0 && headSpecs.length > 0) {
    return (
      <div className={containerClass}>
        {pinnedSection}
        <GroupLoadFailure
          retryTestId={`${testIdPrefix}-label-groups-retry`}
          onRetry={retryFailed}
        />
      </div>
    );
  }

  const buckets = aggregateMultiProfileLabelBuckets({
    computerFacet,
    fallbackFacet: facet,
    groupRef,
    entries: healthyEntries,
  });
  const uncountedHeadNames = [
    ...failedHeadProfiles.map(item => item.name),
    ...deniedHeadProfiles.map(item => item.name),
  ];

  return (
    <div
      className={containerClass}
      data-session-list-scroll={embedded ? undefined : true}
      data-group-by={`label:${facet?.group?.name_key ?? groupRef.fallbackGroupNameKey ?? "missing"}`}
      aria-label={`Sessions grouped by ${groupTitle}`}
    >
      {pinnedSection}
      {deniedHeadProfiles.map(item => (
        <SessionListComputerNote
          key={`head-denied:${item.specKey}`}
          icon={Ban}
          testId={`${testIdPrefix}-label-groups-denied`}
          tone="warning"
        >
          Access to sessions in {item.name} was denied.
        </SessionListComputerNote>
      ))}
      {anyRetryableFailed ? (
        <GroupLoadFailure
          retryTestId={`${testIdPrefix}-label-groups-retry`}
          onRetry={retryFailed}
        />
      ) : null}
      {uncountedHeadNames.length > 0 && buckets.length > 0 ? (
        <SessionListComputerNote
          icon={TriangleAlert}
          testId={`${testIdPrefix}-label-groups-uncounted`}
        >
          Partial counts · Not counted: {uncountedHeadNames.join(", ")}
        </SessionListComputerNote>
      ) : null}
      {buckets.length === 0 ? (
        anyRetryableFailed || anyDenied || sessionListHasPinnedRows(view) ? null : (
          <p className="px-3 py-8 text-center text-small-body text-muted-foreground">
            No matching sessions in {groupTitle}.
          </p>
        )
      ) : (
        buckets.map(bucket => (
          <MultiProfileLabelSection
            key={bucket.key}
            bucket={bucket}
            groupRef={groupRef}
            dataScope={dataScope}
            computerId={computerId}
            labelSources={labelSources}
            props={props}
          />
        ))
      )}
    </div>
  );
}
