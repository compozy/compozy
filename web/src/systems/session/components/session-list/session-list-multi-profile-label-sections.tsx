import { useQueries } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { scopedCatalogFilters } from "../../hooks/use-session-catalog";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { isDeniedLabelQueryError } from "../../hooks/use-multi-profile-cursor-pages";
import {
  computerProfileCatalogs,
  useMultiProfileLabelCatalog,
} from "../../hooks/use-session-list-multi-profile-labels";
import { validateSourceGroupedHeadPage } from "../../lib/session-catalog-label-contract";
import { sessionCatalogPageQueryOptions } from "../../lib/session-catalog-options";
import {
  buildSharedLabelFacets,
  findFacetByGroupRef,
  formatSharedGroupTitle,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "../../lib/session-labels-model";
import { compileLabelReadForSource } from "../../lib/session-labels-query-model";
import { stripLabelQueryParams } from "../../lib/session-labels-target-query";
import type { SessionLabelRef } from "../../lib/session-labels-types";
import { sessionLabelFoldKey } from "../../lib/session-labels-view-state";
import {
  aggregateMultiProfileLabelBuckets,
  missingGroupDisplayName,
  type LabelBucketSpec,
  type MultiProfileHeadEntry,
} from "../../lib/session-list-label-buckets";
import { sessionListHasPinnedRows } from "../../lib/session-list-pinned";
import { sessionListSortParam } from "../../lib/session-list-preferences";
import type { SessionListSingleBodyProps } from "./session-list-body";
import { GroupLoadFailure } from "./session-list-group-note";
import { SessionListLabelSectionFrame } from "./session-list-label-sections";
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
      props={props}
    />
  );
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
  const catalogs = computerProfileCatalogs(labelSources, computerId);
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

  const headSpecs = catalogs.flatMap(src => {
    if (!view.labelView || src.status !== "ok") return [];
    const compiled = compileLabelReadForSource({
      view: { ...view.labelView, columnGroup: null },
      facets: labelSources.facets,
      source: src,
      mode: "list",
      useCommonSortOrder: false,
      isPinnedQuery: false,
    });
    if (compiled.impossible || compiled.blockedByCatalog) return [];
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
    if (emptyRemoteMatch || dataScope === null) return [];
    return [
      {
        sk: sourceCatalogKey(computerId, src.profileId),
        source: src,
        sourceGroupId: compiled.sourceGroupId,
        missingGroupingAxis: compiled.missingGroupingAxis,
        filters: scoped,
      },
    ];
  });

  const queries = useQueries({
    queries: headSpecs.map(spec => ({
      ...sessionCatalogPageQueryOptions(spec.filters, undefined, computerId),
      enabled: dataScope !== null,
    })),
  });

  const healthyEntries: MultiProfileHeadEntry[] = [];
  const retryableHeadIndices: number[] = [];
  let anyLoading = false;
  let anyRetryableFailed = false;
  let anyDenied = false;
  headSpecs.forEach((spec, index) => {
    const q = queries[index]!;
    if (q.isLoading) anyLoading = true;
    if (q.isError) {
      if (isDeniedLabelQueryError(q.error)) anyDenied = true;
      else {
        anyRetryableFailed = true;
        retryableHeadIndices.push(index);
      }
      return;
    }
    if (!q.data) return;
    const contractFailure = validateSourceGroupedHeadPage({
      query: spec.filters,
      page: q.data,
      source: spec.source,
      sourceGroupId: spec.sourceGroupId,
      missingGroupingAxis: spec.missingGroupingAxis,
    });
    if (contractFailure) {
      anyRetryableFailed = true;
      retryableHeadIndices.push(index);
      return;
    }
    healthyEntries.push({
      sourceKey: spec.sk,
      missingGroupingAxis: spec.missingGroupingAxis,
      response: q.data,
    });
  });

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
    for (const index of retryableHeadIndices) {
      void queries[index]?.refetch();
    }
  };

  if (anyRetryableFailed && healthyEntries.length === 0 && headSpecs.length > 0) {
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
  const groupTitle = facet
    ? formatSharedGroupTitle(facet, labelSources.facets)
    : missingGroupDisplayName(facet, groupRef);

  return (
    <div
      className={containerClass}
      data-session-list-scroll={embedded ? undefined : true}
      data-group-by={`label:${facet?.group?.name_key ?? groupRef.fallbackGroupNameKey ?? "missing"}`}
      aria-label={`Sessions grouped by ${groupTitle}`}
    >
      {pinnedSection}
      {anyRetryableFailed ? (
        <GroupLoadFailure
          retryTestId={`${testIdPrefix}-label-groups-retry`}
          onRetry={retryFailed}
        />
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
