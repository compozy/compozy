import { useQuery } from "@tanstack/react-query";
import { ChevronDown, ChevronRight } from "@compozy/ui/icons";
import { Button, Pill, cn } from "@compozy/ui";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { useProfileReadScope, type ProfileScopeParams } from "@/systems/profiles";
import { useActiveWorkspace, type DataScope } from "@/systems/workspace";

import { scopedCatalogFilters, useSessionCatalog } from "../../hooks/use-session-catalog";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { computerProfileCatalogs } from "../../hooks/use-session-list-multi-profile-labels";
import { useSessionListContextThreads } from "../../hooks/use-subagent-context-sessions";
import { sessionCatalogPageQueryOptions } from "../../lib/session-catalog-options";
import {
  findFacetByGroupRef,
  formatSharedGroupTitle,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "../../lib/session-labels-model";
import type { SessionLabelRef } from "../../lib/session-labels-types";
import { sessionLabelFoldKey } from "../../lib/session-labels-view-state";
import {
  missingGroupDisplayName,
  resolveSingleProfileLabelBuckets,
  type LabelBucketSpec,
} from "../../lib/session-list-label-buckets";
import { sessionListHasPinnedRows } from "../../lib/session-list-pinned";
import { sessionListSortParam } from "../../lib/session-list-preferences";
import { SessionListBadgeContext } from "../../lib/session-list-row-badge";
import type { SessionListFilters } from "../../types";
import { SessionListCatalogNavigation } from "./session-list-controls";
import { GroupLoadFailure } from "./session-list-group-note";
import { MultiProfileLabelSectionsBody } from "./session-list-multi-profile-label-sections";
import { SessionListSkeleton } from "./session-list-skeleton";
import { SessionListThreadList } from "./session-list-thread-list";
import type { SessionListSingleBodyProps } from "./session-list-body";

function labelSectionSort(view: SessionListSingleBodyProps["view"]): SessionListFilters["sort"] {
  if (view.groupFilters.label_sort_group) return "label";
  return sessionListSortParam(view.sort, {
    singlePair: Boolean(view.pair),
    shelved: view.shelf !== "active",
  });
}

export function SessionListLabelSectionFrame({
  bucket,
  foldKey,
  collapsed,
  catalog,
  props,
}: {
  bucket: LabelBucketSpec;
  foldKey: string;
  collapsed: boolean;
  catalog: ReturnType<typeof useSessionCatalog>;
  props: SessionListSingleBodyProps;
}) {
  const { view, testIdPrefix, readOnly = false } = props;
  const { threads } = useSessionListContextThreads(catalog.sessions, {
    search: view.search ?? "",
    shelf: view.shelf,
    filtering: view.filtering,
  });

  const ownerOf = view.aggregate ? view.ownerOf : undefined;
  const rowSelection = props.selection ?? props.bulk?.rowSelection;
  const displayCount =
    !collapsed && !catalog.loading && !catalog.failed && catalog.total !== undefined
      ? catalog.total
      : bucket.count;

  return (
    <section
      className="flex flex-col gap-0.5"
      data-testid={`${testIdPrefix}-label-section-${bucket.testIdSuffix}`}
    >
      <button
        type="button"
        aria-expanded={!collapsed}
        onClick={() => view.toggleLabelFold?.(foldKey, false)}
        className={cn(
          "flex min-h-7 w-full items-center gap-1.5 rounded-md px-2 text-left text-eyebrow font-medium text-fg-2",
          "hover:bg-hover focus-visible:shadow-focus-ring focus-visible:outline-none"
        )}
      >
        {collapsed ? (
          <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        ) : (
          <ChevronDown aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        )}
        {bucket.color ? <Pill.Dot color={bucket.color} /> : null}
        <span className="min-w-0 truncate">{bucket.name}</span>
        {bucket.archived ? <span className="text-micro text-subtle">Archived</span> : null}
        <span className="ml-auto shrink-0 tabular-nums text-subtle">{displayCount}</span>
      </button>

      {!collapsed ? (
        <div className="flex flex-col gap-0.5 pl-1">
          {catalog.loading ? (
            <SessionListSkeleton />
          ) : catalog.failed && catalog.sessions.length === 0 ? (
            <GroupLoadFailure
              retryTestId={`${testIdPrefix}-label-section-retry-${bucket.testIdSuffix}`}
              onRetry={catalog.retry}
            />
          ) : (
            <>
              <SessionListBadgeContext value={view.badgeOf}>
                <SessionListThreadList
                  threads={threads}
                  collapsedThreads={props.collapsedThreads}
                  subagentThreads={props.subagentThreads}
                  currentSessionId={props.currentSessionId}
                  ownerOf={ownerOf}
                  onThreadBranchChange={props.onThreadBranchChange}
                  onSelectSession={session => {
                    if (!catalog.placeholder) props.onSelectSession(session);
                  }}
                  selection={readOnly ? undefined : rowSelection}
                  readOnly={readOnly}
                  sessionActions={props.sessionActions}
                  testIdPrefix={testIdPrefix}
                  emptyMessage={null}
                />
              </SessionListBadgeContext>
              <SessionListCatalogNavigation catalog={catalog} />
            </>
          )}
        </div>
      ) : null}
    </section>
  );
}

function SingleProfileLabelSection({
  bucket,
  groupRef,
  sourceGroupId,
  dataScope,
  effectiveLens,
  sectionSort,
  props,
}: {
  bucket: LabelBucketSpec;
  groupRef: SessionLabelRef;
  sourceGroupId: string | null;
  dataScope: DataScope | null;
  effectiveLens: ProfileScopeParams;
  sectionSort: SessionListFilters["sort"];
  props: SessionListSingleBodyProps;
}) {
  const { view } = props;
  const foldKey = sessionLabelFoldKey("list", groupRef, bucket.foldBucketId);
  const collapsed = view.labelView?.folds[foldKey] === true;
  const computerId = view.computerId ?? LOCAL_COMPUTER_ID;

  const sectionFilters: SessionListFilters = {
    ...view.groupFilters,
    sort: sectionSort,
    ...(sourceGroupId
      ? {
          label_group_by: sourceGroupId,
          label_bucket: bucket.bucketId === null ? "none" : bucket.bucketId,
        }
      : {}),
    label_view: "threads",
    skip_total: false,
  };

  const catalog = useSessionCatalog(dataScope, sectionFilters, !collapsed, {
    facets: false,
    lens: effectiveLens,
    computerId,
    matchedWorkspaceIds: view.matchedWorkspaceIds,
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

function SingleProfileLabelSectionsBody({
  props,
  dataScope,
  computerId,
  profileId,
  groupRef,
  labelSources,
  facet,
  containerClass,
}: {
  props: SessionListSingleBodyProps;
  dataScope: DataScope | null;
  computerId: ComputerId;
  profileId: string;
  groupRef: SessionLabelRef;
  labelSources: SessionLabelSourcesModel;
  facet: SharedLabelFacet | undefined;
  containerClass: string;
}) {
  const { view, pinnedSection, embedded = false, testIdPrefix } = props;
  const sk = sourceCatalogKey(computerId, profileId);
  const sourceCatalog = labelSources.bySourceKey.get(sk);
  const sourceGroupId = facet?.bySource.get(sk)?.group?.id ?? null;
  const missingAxis = sourceGroupId === null;
  const effectiveLens: ProfileScopeParams = { profile: profileId };
  const sectionSort = labelSectionSort(view);

  const { label_bucket: _ignoredBucket, ...headBaseFilters } = view.groupFilters;
  const { scoped: headScoped, emptyRemoteMatch: headEmptyRemote } = scopedCatalogFilters(
    dataScope,
    {
      ...headBaseFilters,
      sort: sectionSort,
      ...(sourceGroupId ? { label_group_by: sourceGroupId } : { skip_total: false }),
      label_view: "threads",
      limit: 1,
    },
    effectiveLens,
    computerId,
    view.matchedWorkspaceIds
  );
  const sourceHealthy = sourceCatalog?.status === "ok";
  const needsBucketHead =
    view.catalog === undefined &&
    sourceHealthy &&
    !view.labelCompiled?.blockedByCatalog &&
    !view.labelCompiled?.impossible &&
    dataScope !== null &&
    !headEmptyRemote;
  const bucketHead = useQuery({
    ...sessionCatalogPageQueryOptions(headScoped, undefined, computerId),
    enabled: needsBucketHead,
  });

  if (labelSources.isLoading && !sourceCatalog) {
    return (
      <div className={containerClass}>
        {pinnedSection}
        <SessionListSkeleton />
      </div>
    );
  }
  if (!sourceCatalog) {
    return <div className={containerClass}>{pinnedSection}</div>;
  }
  if (sourceCatalog.status === "loading") {
    return (
      <div className={containerClass}>
        {pinnedSection}
        <SessionListSkeleton />
      </div>
    );
  }
  if (sourceCatalog.status !== "ok") {
    return <div className={containerClass}>{pinnedSection}</div>;
  }

  const headLoading = view.catalog
    ? view.catalog.loading &&
      (missingAxis ? view.catalog.total === undefined : view.catalog.labelBuckets === undefined)
    : needsBucketHead && bucketHead.isLoading;

  if (headLoading) {
    return (
      <div className={containerClass}>
        {pinnedSection}
        <SessionListSkeleton />
      </div>
    );
  }

  const headFailed = view.catalog ? view.catalog.failed : needsBucketHead && bucketHead.isError;
  if (headFailed) {
    const retryHead = view.catalog ? view.catalog.retry : () => void bucketHead.refetch();
    return (
      <div className={containerClass}>
        {pinnedSection}
        <GroupLoadFailure retryTestId={`${testIdPrefix}-label-groups-retry`} onRetry={retryHead} />
      </div>
    );
  }

  const serverBuckets = view.labelCompiled?.impossible
    ? []
    : (view.catalog?.labelBuckets ?? bucketHead.data?.label_buckets);
  const missingAxisTotal = view.labelCompiled?.impossible
    ? 0
    : (view.catalog?.total ?? bucketHead.data?.page.total ?? undefined);
  const buckets = resolveSingleProfileLabelBuckets({
    facet,
    groupRef,
    sourceKey: sk,
    missingAxis,
    serverBuckets,
    missingAxisTotal,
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
      {buckets.length === 0 ? (
        sessionListHasPinnedRows(view) ? null : (
          <p className="px-3 py-8 text-center text-small-body text-muted-foreground">
            No matching sessions in {groupTitle}.
          </p>
        )
      ) : (
        buckets.map(bucket => (
          <SingleProfileLabelSection
            key={bucket.key}
            bucket={bucket}
            groupRef={groupRef}
            sourceGroupId={sourceGroupId}
            dataScope={dataScope}
            effectiveLens={effectiveLens}
            sectionSort={sectionSort}
            props={props}
          />
        ))
      )}
    </div>
  );
}

/**
 * Label-grouped Session List body (`_uiux.md` §E): renders populated sections for one Single group
 * in catalog/shared order (hiding empty List sections, `No {group}` last), preserving Pinned above.
 */
export function SessionListLabelSectionsBody(props: SessionListSingleBodyProps) {
  const { view, pinnedSection, embedded = false, testIdPrefix } = props;
  const { dataScope } = useActiveWorkspace();
  const profile = useProfileReadScope();
  const groupRef = view.labelView?.groupBy ?? null;
  const labelSources = view.labelSources;
  if (!groupRef || !labelSources) return null;

  const invalidation = labelSources.confirmedGroupInvalidation(groupRef, true);
  if (invalidation.invalid) {
    return (
      <div
        className={
          embedded
            ? "flex flex-col gap-2"
            : "flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto scroll-pt-10 px-2"
        }
      >
        {pinnedSection}
        <div
          role="status"
          data-testid={`${testIdPrefix}-label-group-invalid`}
          className="flex items-center justify-between gap-2 rounded-md border border-line bg-surface-2 px-3 py-2 text-eyebrow text-fg-2"
        >
          <span>
            {invalidation.reason ?? "This label group is no longer available for grouping."}
          </span>
          <Button
            size="xs"
            variant="outline"
            onClick={() => view.setLabelView?.({ ...view.labelView!, groupBy: null })}
          >
            Restore grouping
          </Button>
        </div>
      </div>
    );
  }

  const computerId = normalizeComputerId(view.computerId ?? LOCAL_COMPUTER_ID);
  const catalogs = computerProfileCatalogs(labelSources, computerId);
  const explicitProfile =
    !view.aggregate && "profile" in profile.params && profile.params.profile
      ? profile.params.profile
      : undefined;
  const singleProfileId =
    explicitProfile ?? (catalogs.length === 1 ? catalogs[0]!.profileId : undefined);
  const isMultiProfile = explicitProfile === undefined && catalogs.length > 1;
  const facet = findFacetByGroupRef(labelSources.facets, groupRef);
  const containerClass = embedded
    ? "flex flex-col gap-1"
    : "flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto scroll-pt-10 px-2";

  if (isMultiProfile) {
    return (
      <MultiProfileLabelSectionsBody
        props={props}
        dataScope={dataScope}
        computerId={computerId}
        groupRef={groupRef}
        labelSources={labelSources}
        facet={facet}
        containerClass={containerClass}
      />
    );
  }

  return (
    <SingleProfileLabelSectionsBody
      props={props}
      dataScope={dataScope}
      computerId={computerId}
      profileId={singleProfileId ?? groupRef.profileId ?? "default"}
      groupRef={groupRef}
      labelSources={labelSources}
      facet={facet}
      containerClass={containerClass}
    />
  );
}
