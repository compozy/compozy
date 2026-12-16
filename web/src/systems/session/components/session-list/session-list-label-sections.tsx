import { hashKey, QueryClientContext, useQuery } from "@tanstack/react-query";
import { Ban } from "@compozy/ui/icons";
import { useContext } from "react";
import { Button } from "@compozy/ui";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { useProfileReadScope, type ProfileScopeParams } from "@/systems/profiles";
import { useActiveWorkspace, type DataScope } from "@/systems/workspace";

import { useLabeledCatalogGateStore } from "../../hooks/use-labeled-catalog-gate";
import { useAcceptValidatedLabeledHeads } from "../../hooks/use-labeled-head-acceptance";
import { isDeniedLabelQueryError } from "../../hooks/use-multi-profile-cursor-pages";
import { scopedCatalogFilters, useSessionCatalog } from "../../hooks/use-session-catalog";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { computerProfileCatalogs } from "../../hooks/use-session-list-multi-profile-labels";
import { isValidSourceGroupedBuckets } from "../../lib/session-catalog-label-contract";
import {
  sessionCatalogOptions,
  sessionCatalogPageQueryOptions,
} from "../../lib/session-catalog-options";
import {
  labeledHeadRecoveryQueryOptions,
  type LabeledHeadAcceptanceTarget,
} from "../../lib/session-labeled-head-denial";
import {
  findFacetByGroupRef,
  formatSharedGroupTitle,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "../../lib/session-labels-model";
import type { SessionLabelRef } from "../../lib/session-labels-types";
import { sessionLabelFoldKey } from "../../lib/session-labels-view-state";
import {
  buildOfflineGroupedLabelBuckets,
  missingGroupDisplayName,
  resolveSingleProfileLabelBuckets,
  type LabelBucketSpec,
} from "../../lib/session-list-label-buckets";
import { sessionListHasPinnedRows } from "../../lib/session-list-pinned";
import { sessionListSortParam } from "../../lib/session-list-preferences";
import { readCachedOfflineLabelMatchesForComputer } from "../../lib/session-offline-catalog";
import type { SessionListFilters } from "../../types";
import type { SessionListSingleBodyProps } from "./session-list-body";
import { SessionListComputerNote } from "./session-list-computer-note";
import { GroupLoadFailure } from "./session-list-group-note";
import {
  OfflineLabelSectionList,
  SessionListLabelSectionFrame,
} from "./session-list-label-section-frame";
import { MultiProfileLabelSectionsBody } from "./session-list-multi-profile-label-sections";
import { SessionListSkeleton } from "./session-list-skeleton";

export { SessionListLabelSectionFrame };

function labelSectionSort(view: SessionListSingleBodyProps["view"]): SessionListFilters["sort"] {
  if (view.groupFilters.label_sort_group) return "label";
  return sessionListSortParam(view.sort, {
    singlePair: Boolean(view.pair),
    shelved: view.shelf !== "active",
  });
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
  const queryClient = useContext(QueryClientContext);
  const sk = sourceCatalogKey(computerId, profileId);
  const sourceCatalog = labelSources.bySourceKey.get(sk);
  const isOffline = sourceCatalog?.status === "offline";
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
  const gateStore = useLabeledCatalogGateStore(queryClient, true);
  const needsBucketHead =
    !isOffline &&
    view.catalog === undefined &&
    sourceHealthy &&
    !view.labelCompiled?.blockedByCatalog &&
    !view.labelCompiled?.impossible &&
    dataScope !== null &&
    !headEmptyRemote;
  const bucketHeadDecision = needsBucketHead
    ? (gateStore?.evaluateHeadRead(headScoped, computerId, profileId) ?? "ok")
    : "ok";
  const bucketHead = useQuery({
    ...sessionCatalogPageQueryOptions(headScoped, undefined, computerId),
    ...labeledHeadRecoveryQueryOptions(bucketHeadDecision !== "ok"),
    enabled: needsBucketHead,
  });

  // `#827`: strictly consume ONE head response (`view.catalog` OR `bucketHead`), never combining
  // fields across a disabled `bucketHead` cache entry and `view.catalog`.
  const serverBuckets = view.labelCompiled?.impossible
    ? []
    : view.catalog !== undefined
      ? view.catalog.labelBuckets
      : bucketHead.data?.label_buckets;
  const missingAxisTotal = view.labelCompiled?.impossible
    ? 0
    : view.catalog !== undefined
      ? view.catalog.total
      : (bucketHead.data?.page.total ?? undefined);
  const headActive = view.catalog !== undefined || needsBucketHead;
  const headInvalidBuckets =
    !view.labelCompiled?.impossible &&
    headActive &&
    !missingAxis &&
    Boolean(sourceCatalog) &&
    !isValidSourceGroupedBuckets(serverBuckets, sourceCatalog!, sourceGroupId);
  const headInvalidMissingTotal =
    !view.labelCompiled?.impossible &&
    headActive &&
    missingAxis &&
    (typeof missingAxisTotal !== "number" ||
      !Number.isSafeInteger(missingAxisTotal) ||
      missingAxisTotal < 0);
  const headValidOnline =
    !isOffline &&
    sourceHealthy &&
    !headInvalidBuckets &&
    !headInvalidMissingTotal &&
    (view.catalog
      ? !view.catalog.loading && !view.catalog.denied && !view.catalog.failed
      : needsBucketHead &&
        !bucketHead.isLoading &&
        !bucketHead.isError &&
        Boolean(bucketHead.data));
  const acceptedHeads: LabeledHeadAcceptanceTarget[] = [];
  if (headValidOnline) {
    if (view.catalog?.headAcceptanceTarget) {
      acceptedHeads.push(view.catalog.headAcceptanceTarget);
    } else if (needsBucketHead && bucketHeadDecision === "validate_candidate") {
      acceptedHeads.push({ computerId, profileId, filters: headScoped });
    }
  }
  useAcceptValidatedLabeledHeads(gateStore, acceptedHeads);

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
  const groupTitle = facet
    ? formatSharedGroupTitle(facet, labelSources.facets)
    : missingGroupDisplayName(facet, groupRef);

  if (isOffline) {
    // `#824`: check offline denial against the exact head query hash consumed when online
    // (7-segment infinite hash when `view.catalog` owns the head; 8-segment first-page otherwise).
    const consumedHeadHash =
      view.catalog !== undefined
        ? (view.catalog.headQueryHash ??
          hashKey(sessionCatalogOptions(headScoped, computerId).queryKey))
        : undefined;
    if (gateStore?.isHeadQueryDenied(headScoped, computerId, profileId, consumedHeadHash)) {
      return (
        <div className={containerClass}>
          {pinnedSection}
          <SessionListComputerNote
            icon={Ban}
            testId={`${testIdPrefix}-label-groups-denied`}
            tone="warning"
          >
            Access to sessions in {sourceCatalog.profileName} was denied.
          </SessionListComputerNote>
        </div>
      );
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
      computerFacet: facet,
      fallbackFacet: facet,
      groupRef,
      byProfile: matched.byProfile.filter(entry => entry.sourceKey === sk),
    });
    return (
      <OfflineLabelSectionList
        offlineBuckets={offlineBuckets}
        groupRef={groupRef}
        groupTitle={groupTitle}
        containerClass={containerClass}
        facet={facet}
        props={props}
      />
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

  const headDenied = view.catalog
    ? Boolean(view.catalog.denied)
    : needsBucketHead &&
      (bucketHeadDecision === "denied" ||
        (bucketHead.isError &&
          (bucketHeadDecision !== "ok" || isDeniedLabelQueryError(bucketHead.error))));
  const headCandidateRejected =
    (headInvalidBuckets || headInvalidMissingTotal) &&
    (Boolean(view.catalog?.headAcceptanceTarget) ||
      (needsBucketHead && bucketHeadDecision !== "ok"));
  if (headDenied || headCandidateRejected) {
    return (
      <div className={containerClass}>
        {pinnedSection}
        <SessionListComputerNote
          icon={Ban}
          testId={`${testIdPrefix}-label-groups-denied`}
          tone="warning"
        >
          Access to sessions in {sourceCatalog.profileName} was denied.
        </SessionListComputerNote>
      </div>
    );
  }

  const headFailed =
    (view.catalog ? view.catalog.failed : needsBucketHead && bucketHead.isError) ||
    headInvalidBuckets ||
    headInvalidMissingTotal;
  if (headFailed) {
    const retryHead = view.catalog ? view.catalog.retry : () => void bucketHead.refetch();
    return (
      <div className={containerClass}>
        {pinnedSection}
        <GroupLoadFailure retryTestId={`${testIdPrefix}-label-groups-retry`} onRetry={retryHead} />
      </div>
    );
  }

  const buckets = resolveSingleProfileLabelBuckets({
    facet,
    groupRef,
    sourceKey: sk,
    missingAxis,
    serverBuckets,
    missingAxisTotal,
  });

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
