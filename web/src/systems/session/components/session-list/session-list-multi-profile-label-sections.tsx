import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { Ban, TriangleAlert } from "@compozy/ui/icons";
import { useContext } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { useLabeledCatalogGateStore } from "../../hooks/use-labeled-catalog-gate";
import { useAcceptValidatedLabeledHeads } from "../../hooks/use-labeled-head-acceptance";
import { isDeniedLabelQueryError } from "../../hooks/use-multi-profile-cursor-pages";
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
import { formatSharedGroupTitle, type SharedLabelFacet } from "../../lib/session-labels-model";
import type { SessionLabelRef, SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import { sessionLabelFoldKey } from "../../lib/session-labels-view-state";
import {
  aggregateMultiProfileLabelBuckets,
  buildOfflineGroupedLabelBuckets,
  missingGroupDisplayName,
  type LabelBucketSpec,
  type MultiProfileHeadEntry,
} from "../../lib/session-list-label-buckets";
import {
  collectMultiProfileHeadInputs,
  collectOfflineDeniedMultiProfiles,
  resolveMultiProfileComputerFacet,
  type MultiProfileHeadSpec,
} from "../../lib/session-list-label-sections-helpers";
import { sessionListHasPriorityRows } from "../../lib/session-list-needs-you";
import { readCachedOfflineLabelMatchesForComputer } from "../../lib/session-offline-catalog";
import type { SessionCatalogPageResponse } from "../../types";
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

function MultiProfileOfflineLabelSections({
  catalogs,
  buildSpec,
  gateStore,
  computerId,
  dataScope,
  labelSources,
  computerFacet,
  facet,
  groupRef,
  groupTitle,
  containerClass,
  props,
}: {
  catalogs: readonly SessionLabelSourceCatalog[];
  buildSpec: (src: SessionLabelSourceCatalog) => MultiProfileHeadSpec | null;
  gateStore: ReturnType<typeof useLabeledCatalogGateStore>;
  computerId: ComputerId;
  dataScope: DataScope | null;
  labelSources: SessionLabelSourcesModel;
  computerFacet: SharedLabelFacet | undefined;
  facet: SharedLabelFacet | undefined;
  groupRef: SessionLabelRef;
  groupTitle: string;
  containerClass: string;
  props: SessionListSingleBodyProps;
}) {
  const { view, testIdPrefix } = props;
  const queryClient = useContext(QueryClientContext);
  const { offlineDeniedProfiles, offlineDeniedKeys } = collectOfflineDeniedMultiProfiles({
    catalogs,
    buildSpec,
    gateStore,
    computerId,
  });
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

function MultiProfileHeadIssueBanners({
  deniedHeadProfiles,
  anyRetryableFailed,
  uncountedHeadNames,
  hasBuckets,
  testIdPrefix,
  onRetry,
}: {
  deniedHeadProfiles: readonly MultiProfileLabelSourceIssue[];
  anyRetryableFailed: boolean;
  uncountedHeadNames: readonly string[];
  hasBuckets: boolean;
  testIdPrefix: string;
  onRetry: () => void;
}) {
  return (
    <>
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
        <GroupLoadFailure retryTestId={`${testIdPrefix}-label-groups-retry`} onRetry={onRetry} />
      ) : null}
      {uncountedHeadNames.length > 0 && hasBuckets ? (
        <SessionListComputerNote
          icon={TriangleAlert}
          testId={`${testIdPrefix}-label-groups-uncounted`}
        >
          Partial counts · Not counted: {uncountedHeadNames.join(", ")}
        </SessionListComputerNote>
      ) : null}
    </>
  );
}

function deriveMultiProfileBodyState({
  catalogs,
  headSpecsCount,
  anyLoading,
  healthyCount,
  failedHeadProfiles,
  deniedHeadProfiles,
  bucketsCount,
  hasPinnedRows,
}: {
  catalogs: readonly SessionLabelSourceCatalog[];
  headSpecsCount: number;
  anyLoading: boolean;
  healthyCount: number;
  failedHeadProfiles: readonly MultiProfileLabelSourceIssue[];
  deniedHeadProfiles: readonly MultiProfileLabelSourceIssue[];
  bucketsCount: number;
  hasPinnedRows: boolean;
}) {
  const hasLoadingCatalog = catalogs.some(src => src.status === "loading");
  const showSkeleton =
    (anyLoading || (headSpecsCount === 0 && hasLoadingCatalog)) && healthyCount === 0;
  const anyRetryableFailed = failedHeadProfiles.length > 0;
  const anyDenied = deniedHeadProfiles.length > 0;
  const showFullFailure =
    anyRetryableFailed && !anyDenied && healthyCount === 0 && headSpecsCount > 0;
  const uncountedHeadNames = [
    ...failedHeadProfiles.map(item => item.name),
    ...deniedHeadProfiles.map(item => item.name),
  ];
  const showEmpty = bucketsCount === 0 && !anyRetryableFailed && !anyDenied && !hasPinnedRows;
  return {
    showSkeleton,
    anyRetryableFailed,
    showFullFailure,
    uncountedHeadNames,
    showEmpty,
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
  const computerFacet = resolveMultiProfileComputerFacet(catalogs, groupRef, facet);
  const gateStore = useLabeledCatalogGateStore(queryClient, true);

  const { buildSpec, headSpecs } = collectMultiProfileHeadInputs({
    catalogs,
    isOffline,
    view,
    labelSources,
    dataScope,
    computerId,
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

  const evaluated = evaluateMultiProfileHeadQueries({
    isOffline,
    computerId,
    headSpecs,
    queries,
    gateStore,
  });
  useAcceptValidatedLabeledHeads(gateStore, evaluated.acceptedHeads);

  const groupTitle = facet
    ? formatSharedGroupTitle(facet, labelSources.facets)
    : missingGroupDisplayName(facet, groupRef);

  if (isOffline) {
    return (
      <MultiProfileOfflineLabelSections
        buildSpec={buildSpec}
        catalogs={catalogs}
        computerFacet={computerFacet}
        computerId={computerId}
        containerClass={containerClass}
        dataScope={dataScope}
        facet={facet}
        gateStore={gateStore}
        groupRef={groupRef}
        groupTitle={groupTitle}
        labelSources={labelSources}
        props={props}
      />
    );
  }

  const buckets = aggregateMultiProfileLabelBuckets({
    computerFacet,
    fallbackFacet: facet,
    groupRef,
    entries: evaluated.healthyEntries,
  });
  const bodyState = deriveMultiProfileBodyState({
    catalogs,
    headSpecsCount: headSpecs.length,
    anyLoading: evaluated.anyLoading,
    healthyCount: evaluated.healthyEntries.length,
    failedHeadProfiles: evaluated.failedHeadProfiles,
    deniedHeadProfiles: evaluated.deniedHeadProfiles,
    bucketsCount: buckets.length,
    hasPinnedRows: sessionListHasPriorityRows(view),
  });

  if (bodyState.showSkeleton) {
    return (
      <div className={containerClass}>
        {pinnedSection}
        <SessionListSkeleton />
      </div>
    );
  }

  const retryFailed = () => {
    for (const idx of evaluated.retryableQueryIndices) {
      void queries[idx]?.refetch();
    }
  };

  if (bodyState.showFullFailure) {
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

  return (
    <div
      className={containerClass}
      data-session-list-scroll={embedded ? undefined : true}
      data-group-by={`label:${facet?.group?.name_key ?? groupRef.fallbackGroupNameKey ?? "missing"}`}
      aria-label={`Sessions grouped by ${groupTitle}`}
    >
      {pinnedSection}
      <MultiProfileHeadIssueBanners
        anyRetryableFailed={bodyState.anyRetryableFailed}
        deniedHeadProfiles={evaluated.deniedHeadProfiles}
        hasBuckets={buckets.length > 0}
        onRetry={retryFailed}
        testIdPrefix={testIdPrefix}
        uncountedHeadNames={bodyState.uncountedHeadNames}
      />
      {bodyState.showEmpty ? (
        <p className="px-3 py-8 text-center text-small-body text-muted-foreground">
          No matching sessions in {groupTitle}.
        </p>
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
