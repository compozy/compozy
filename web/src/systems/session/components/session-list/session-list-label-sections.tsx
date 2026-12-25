import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { isMultipleLabelGrouping } from "../../lib/session-labels-model";
import { QueryClientContext, useQuery } from "@tanstack/react-query";
import { Ban } from "@compozy/ui/icons";
import { useContext } from "react";
import { Button } from "@compozy/ui";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { useProfileReadScope, type ProfileScopeParams } from "@/systems/profiles";
import { useActiveWorkspace, type DataScope } from "@/systems/workspace";

import { SessionListExcludedLabelGroupContext } from "../../contexts/session-list-excluded-label-group-context";
import { useLabeledCatalogGateStore } from "../../hooks/use-labeled-catalog-gate";
import { useAcceptValidatedLabeledHeads } from "../../hooks/use-labeled-head-acceptance";
import { useSessionCatalog } from "../../hooks/use-session-catalog";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { computerProfileCatalogs } from "../../hooks/use-session-list-multi-profile-labels";
import { sessionCatalogPageQueryOptions } from "../../lib/session-catalog-options";
import { labeledHeadRecoveryQueryOptions } from "../../lib/session-labeled-head-denial";
import {
  findFacetByGroupRef,
  formatSharedGroupTitle,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "../../lib/session-labels-model";
import type { SessionLabelRef, SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import {
  missingGroupDisplayName,
  resolveSingleProfileLabelBuckets,
  type LabelBucketSpec,
} from "../../lib/session-list-label-buckets";
import {
  evaluateSingleProfileHeadState,
  resolveLabelSectionsProfileMode,
  resolveSingleProfileHeadPlan,
  sessionListLabelFold,
} from "../../lib/session-list-label-sections-helpers";
import { labelSectionOccurrenceKey } from "../../lib/session-list-label-occurrence";
import { sessionListHasPriorityRows } from "../../lib/session-list-needs-you";
import { sessionListSortParam } from "../../lib/session-list-preferences";
import type { SessionListFilters } from "../../types";
import type { SessionListSingleBodyProps } from "./session-list-body";
import { SessionListComputerNote } from "./session-list-computer-note";
import { GroupLoadFailure } from "./session-list-group-note";
import { SessionListLabelSectionFrame } from "./session-list-label-section-frame";
import { SingleProfileOfflineBody } from "./session-list-label-section-offline";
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
  sectionIndex,
  multiple,
  groupRef,
  sourceGroupId,
  dataScope,
  effectiveLens,
  sectionSort,
  props,
}: {
  bucket: LabelBucketSpec;
  sectionIndex: number;
  multiple: boolean;
  groupRef: SessionLabelRef;
  sourceGroupId: string | null;
  dataScope: DataScope | null;
  effectiveLens: ProfileScopeParams;
  sectionSort: SessionListFilters["sort"];
  props: SessionListSingleBodyProps;
}) {
  const { view } = props;
  const { foldKey, collapsed } = sessionListLabelFold(view, groupRef, bucket.foldBucketId);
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
      sectionIndex={sectionIndex}
      occurrenceKey={labelSectionOccurrenceKey(multiple, bucket.key)}
      foldKey={foldKey}
      collapsed={collapsed}
      catalog={catalog}
      props={props}
    />
  );
}

interface SingleProfileOnlineResultProps {
  headState: ReturnType<typeof evaluateSingleProfileHeadState>;
  sourceCatalog: SessionLabelSourceCatalog;
  facet: SharedLabelFacet | undefined;
  groupRef: SessionLabelRef;
  groupTitle: string;
  sk: string;
  missingAxis: boolean;
  sourceGroupId: string | null;
  dataScope: DataScope | null;
  effectiveLens: ProfileScopeParams;
  sectionSort: SessionListFilters["sort"];
  containerClass: string;
  props: SessionListSingleBodyProps;
  retryBucketHead: () => void;
}

function SingleProfileLabelSectionsOnlineResult(input: SingleProfileOnlineResultProps) {
  const locale = useLocale();

  const {
    headState,
    sourceCatalog,
    facet,
    groupRef,
    groupTitle,
    sk,
    missingAxis,
    sourceGroupId,
    dataScope,
    effectiveLens,
    sectionSort,
    containerClass,
    props,
    retryBucketHead,
  } = input;
  const { view, pinnedSection, embedded = false, testIdPrefix } = props;
  if (headState.headLoading) {
    return (
      <div className={containerClass}>
        {pinnedSection}
        <SessionListSkeleton />
        {props.searchAll}
      </div>
    );
  }
  if (headState.headDenied || headState.headCandidateRejected) {
    return (
      <div className={containerClass}>
        {pinnedSection}
        <SessionListComputerNote
          icon={Ban}
          testId={`${testIdPrefix}-label-groups-denied`}
          tone="warning"
        >
          {m.session_sidebar_access_to_sessions_in({}, { locale })} {sourceCatalog.profileName}{" "}
          {m.session_sidebar_was_denied({}, { locale })}
        </SessionListComputerNote>
        {props.searchAll}
      </div>
    );
  }
  if (headState.headFailed) {
    return (
      <div className={containerClass}>
        {pinnedSection}
        <GroupLoadFailure
          retryTestId={`${testIdPrefix}-label-groups-retry`}
          onRetry={view.catalog ? view.catalog.retry : retryBucketHead}
        />
        {props.searchAll}
      </div>
    );
  }
  const multiple = isMultipleLabelGrouping(groupRef, facet);
  const buckets = resolveSingleProfileLabelBuckets(
    {
      facet,
      groupRef,
      sourceKey: sk,
      missingAxis,
      serverBuckets: headState.serverBuckets,
      missingAxisTotal: headState.missingAxisTotal,
    },
    locale
  );
  return (
    <div
      className={containerClass}
      data-session-list-scroll={embedded ? undefined : true}
      data-group-by={`label:${facet?.group?.name_key ?? groupRef.fallbackGroupNameKey ?? "missing"}`}
      aria-label={m.session_sidebar_sessions_grouped_by_group_title(
        { group_title: groupTitle },
        { locale }
      )}
    >
      {pinnedSection}
      {buckets.length === 0 ? (
        sessionListHasPriorityRows(view) ? null : (
          <p className="px-3 py-8 text-center text-small-body text-muted-foreground">
            {m.session_sidebar_no_matching_sessions_in({}, { locale })} {groupTitle}.
          </p>
        )
      ) : (
        buckets.map((bucket, index) => (
          <SingleProfileLabelSection
            key={bucket.key}
            bucket={bucket}
            sectionIndex={index}
            multiple={multiple}
            groupRef={groupRef}
            sourceGroupId={sourceGroupId}
            dataScope={dataScope}
            effectiveLens={effectiveLens}
            sectionSort={sectionSort}
            props={props}
          />
        ))
      )}
      {props.searchAll}
    </div>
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
  const locale = useLocale();

  const { view, pinnedSection } = props;
  const queryClient = useContext(QueryClientContext);
  const sk = sourceCatalogKey(computerId, profileId);
  const sourceCatalog = labelSources.bySourceKey.get(sk);
  const sourceGroupId = facet?.bySource.get(sk)?.group?.id ?? null;
  const missingAxis = sourceGroupId === null;
  const effectiveLens: ProfileScopeParams = { profile: profileId };
  const sectionSort = labelSectionSort(view);
  const gateStore = useLabeledCatalogGateStore(queryClient, true);
  const plan = resolveSingleProfileHeadPlan({
    view,
    dataScope,
    effectiveLens,
    computerId,
    profileId,
    sourceCatalog,
    sourceGroupId,
    sectionSort,
    gateStore,
  });
  const bucketHead = useQuery({
    ...sessionCatalogPageQueryOptions(plan.headScoped, undefined, computerId),
    ...labeledHeadRecoveryQueryOptions(plan.bucketHeadDecision !== "ok"),
    enabled: plan.needsBucketHead,
  });
  const headState = evaluateSingleProfileHeadState(
    {
      view,
      computerId,
      profileId,
      sourceCatalog,
      sourceGroupId,
      missingAxis,
      isOffline: plan.isOffline,
      sourceHealthy: plan.sourceHealthy,
      needsBucketHead: plan.needsBucketHead,
      bucketHeadDecision: plan.bucketHeadDecision,
      headScoped: plan.headScoped,
      bucketHead,
    },
    locale
  );
  useAcceptValidatedLabeledHeads(gateStore, headState.acceptedHeads);

  if (!sourceCatalog || sourceCatalog.status === "loading") {
    return (
      <div className={containerClass}>
        {pinnedSection}
        {sourceCatalog?.status === "loading" || labelSources.isLoading ? (
          <SessionListSkeleton />
        ) : null}
        {props.searchAll}
      </div>
    );
  }
  const groupTitle = facet
    ? formatSharedGroupTitle(facet, labelSources.facets, locale)
    : missingGroupDisplayName(facet, groupRef, locale);

  if (plan.isOffline) {
    return (
      <SingleProfileOfflineBody
        computerId={computerId}
        containerClass={containerClass}
        dataScope={dataScope}
        facet={facet}
        gateStore={gateStore}
        groupRef={groupRef}
        groupTitle={groupTitle}
        headScoped={plan.headScoped}
        labelSources={labelSources}
        profileId={profileId}
        props={props}
        sk={sk}
        sourceCatalog={sourceCatalog}
      />
    );
  }
  if (sourceCatalog.status !== "ok") {
    return (
      <div className={containerClass}>
        {pinnedSection}
        {props.searchAll}
      </div>
    );
  }

  return (
    <SingleProfileLabelSectionsOnlineResult
      containerClass={containerClass}
      dataScope={dataScope}
      effectiveLens={effectiveLens}
      facet={facet}
      groupRef={groupRef}
      groupTitle={groupTitle}
      headState={headState}
      missingAxis={missingAxis}
      props={props}
      retryBucketHead={() => void bucketHead.refetch()}
      sectionSort={sectionSort}
      sk={sk}
      sourceCatalog={sourceCatalog}
      sourceGroupId={sourceGroupId}
    />
  );
}

function InvalidLabelGroupNotice({
  embedded,
  pinnedSection,
  searchAll,
  testIdPrefix,
  reason,
  onRestore,
}: {
  embedded: boolean;
  pinnedSection: SessionListSingleBodyProps["pinnedSection"];
  searchAll: SessionListSingleBodyProps["searchAll"];
  testIdPrefix: string;
  reason?: string;
  onRestore: () => void;
}) {
  const locale = useLocale();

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
          {reason ?? m.session_sidebar_this_label_group_is_no_longer_available_for({}, { locale })}
        </span>
        <Button size="xs" variant="outline" onClick={onRestore}>
          {m.session_sidebar_restore_grouping({}, { locale })}
        </Button>
      </div>
      {searchAll}
    </div>
  );
}

/**
 * Label-grouped Session List body (`_uiux.md` §E): renders populated sections for one named group
 * in catalog/shared order (hiding empty List sections, `No {group}` last), preserving Pinned above.
 */
export function SessionListLabelSectionsBody(props: SessionListSingleBodyProps) {
  const { view, pinnedSection, embedded = false, testIdPrefix } = props;
  const { dataScope } = useActiveWorkspace();
  const profile = useProfileReadScope();
  const groupRef = view.labelView?.groupBy ?? null;
  const labelSources = view.labelSources;
  if (!groupRef || !labelSources) return null;

  const invalidation = labelSources.confirmedGroupInvalidation(groupRef);
  if (invalidation.invalid) {
    return (
      <InvalidLabelGroupNotice
        embedded={embedded}
        onRestore={() => view.setLabelView?.({ ...view.labelView!, groupBy: null })}
        pinnedSection={pinnedSection}
        reason={invalidation.reason}
        searchAll={props.searchAll}
        testIdPrefix={testIdPrefix}
      />
    );
  }

  const computerId = normalizeComputerId(view.computerId ?? LOCAL_COMPUTER_ID);
  const catalogs = computerProfileCatalogs(labelSources, computerId);
  const { isMultiProfile, resolvedProfileId } = resolveLabelSectionsProfileMode({
    view,
    profileParams: profile.params,
    catalogs,
    groupRef,
  });
  const facet = findFacetByGroupRef(labelSources.facets, groupRef);
  const excludedGroupIds = new Set<string>([groupRef.id]);
  if (facet) {
    for (const sourceFacet of facet.bySource.values()) {
      if (sourceFacet.group?.id) excludedGroupIds.add(sourceFacet.group.id);
    }
  }
  const containerClass = embedded
    ? "flex flex-col gap-1"
    : "flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto scroll-pt-10 px-2";

  if (isMultiProfile) {
    return (
      <SessionListExcludedLabelGroupContext value={excludedGroupIds}>
        <MultiProfileLabelSectionsBody
          props={props}
          dataScope={dataScope}
          computerId={computerId}
          groupRef={groupRef}
          labelSources={labelSources}
          facet={facet}
          containerClass={containerClass}
        />
      </SessionListExcludedLabelGroupContext>
    );
  }

  return (
    <SessionListExcludedLabelGroupContext value={excludedGroupIds}>
      <SingleProfileLabelSectionsBody
        props={props}
        dataScope={dataScope}
        computerId={computerId}
        profileId={resolvedProfileId}
        groupRef={groupRef}
        labelSources={labelSources}
        facet={facet}
        containerClass={containerClass}
      />
    </SessionListExcludedLabelGroupContext>
  );
}
