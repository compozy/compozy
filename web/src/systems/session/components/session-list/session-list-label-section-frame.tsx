import { Ban, ChevronDown, ChevronRight, TriangleAlert } from "@compozy/ui/icons";
import { Pill, cn } from "@compozy/ui";

import { ScopedComputerError } from "@/systems/computers";

import type { useSessionCatalog } from "../../hooks/use-session-catalog";
import type {
  MultiProfileLabelSourceFailure,
  MultiProfileLabelSourceIssue,
} from "../../hooks/use-session-list-multi-profile-labels";
import { useSessionListContextThreads } from "../../hooks/use-subagent-context-sessions";
import type { SharedLabelFacet } from "../../lib/session-labels-model";
import type { SessionLabelRef } from "../../lib/session-labels-types";
import { sessionLabelFoldKey } from "../../lib/session-labels-view-state";
import {
  formatLabelBucketAriaLabel,
  labelBucketEffectiveCount,
  type LabelBucketSpec,
  type OfflineGroupedLabelBucket,
} from "../../lib/session-list-label-buckets";
import { sessionListHasPinnedRows } from "../../lib/session-list-pinned";
import { SessionListBadgeContext } from "../../lib/session-list-row-badge";
import type { SessionListSingleBodyProps } from "./session-list-body";
import { SessionListComputerNote } from "./session-list-computer-note";
import { SessionListCatalogNavigation } from "./session-list-controls";
import { GroupLoadFailure } from "./session-list-group-note";
import { SessionListSkeleton } from "./session-list-skeleton";
import { SessionListThreadList } from "./session-list-thread-list";

export function SessionListLabelSectionFrame({
  bucket,
  foldKey,
  collapsed,
  catalog,
  props,
  offline = false,
  healthyTotal,
  partialTotal = false,
  failedProfiles = [],
  deniedProfiles = [],
  unavailableSpecKeys,
}: {
  bucket: LabelBucketSpec;
  foldKey: string;
  collapsed: boolean;
  catalog: ReturnType<typeof useSessionCatalog>;
  props: SessionListSingleBodyProps;
  offline?: boolean;
  healthyTotal?: number;
  partialTotal?: boolean;
  failedProfiles?: readonly MultiProfileLabelSourceFailure[];
  deniedProfiles?: readonly MultiProfileLabelSourceIssue[];
  unavailableSpecKeys?: ReadonlySet<string>;
}) {
  const { view, testIdPrefix, readOnly = false } = props;
  const isOfflineBucket = offline || Boolean(bucket.offline);
  const effectiveReadOnly = readOnly || isOfflineBucket;
  const { threads } = useSessionListContextThreads(catalog.sessions, {
    search: view.search ?? "",
    shelf: view.shelf,
    filtering: view.filtering,
  });

  const ownerOf = view.aggregate ? view.ownerOf : undefined;
  const rowSelection = props.selection ?? props.bulk?.rowSelection;
  const hasMultiIssues = partialTotal || (unavailableSpecKeys?.size ?? 0) > 0;
  const singleProfileDenied = Boolean(catalog.denied) && deniedProfiles.length === 0;
  const countUnavailable = singleProfileDenied || Boolean(catalog.countUnavailable);
  const displayCount =
    isOfflineBucket || countUnavailable
      ? undefined
      : hasMultiIssues
        ? labelBucketEffectiveCount(
            bucket,
            unavailableSpecKeys,
            collapsed ? undefined : healthyTotal
          )
        : collapsed
          ? bucket.count
          : !catalog.loading && !catalog.failed && catalog.total !== undefined
            ? catalog.total
            : bucket.count;
  const ariaLabel = formatLabelBucketAriaLabel(
    bucket,
    displayCount,
    hasMultiIssues && displayCount !== undefined
  );
  const sectionPrefix = `${testIdPrefix}-label-section-${bucket.testIdSuffix}`;
  const uncountedNames = [
    ...failedProfiles.map(item => item.name),
    ...deniedProfiles.map(item => item.name),
  ];
  const hasProfileFailures = failedProfiles.length > 0;
  const hasProfileDenials = deniedProfiles.length > 0;

  return (
    <section className="flex flex-col gap-0.5" data-testid={sectionPrefix}>
      <button
        type="button"
        aria-expanded={!collapsed}
        aria-label={ariaLabel}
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
        {displayCount !== undefined ? (
          <span
            data-testid={`${testIdPrefix}-label-section-count-${bucket.testIdSuffix}`}
            className="ml-auto shrink-0 tabular-nums text-subtle"
          >
            {displayCount}
          </span>
        ) : null}
      </button>

      {!collapsed ? (
        <div className="flex flex-col gap-0.5 pl-1">
          {singleProfileDenied ? (
            <SessionListComputerNote icon={Ban} testId={`${sectionPrefix}-denied`} tone="warning">
              Access to sessions in this section was denied.
            </SessionListComputerNote>
          ) : catalog.loading && catalog.sessions.length === 0 ? (
            <SessionListSkeleton />
          ) : catalog.failed &&
            catalog.sessions.length === 0 &&
            !hasProfileDenials &&
            !hasProfileFailures ? (
            <GroupLoadFailure
              retryTestId={`${testIdPrefix}-label-section-retry-${bucket.testIdSuffix}`}
              onRetry={catalog.retry}
            />
          ) : catalog.failed && catalog.sessions.length === 0 && !hasProfileDenials ? (
            <GroupLoadFailure
              retryTestId={`${testIdPrefix}-label-section-retry-${bucket.testIdSuffix}`}
              onRetry={() => {
                for (const item of failedProfiles) item.retry();
              }}
            />
          ) : (
            <>
              {threads.length > 0 || (!hasProfileDenials && !hasProfileFailures) ? (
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
                    selection={effectiveReadOnly ? undefined : rowSelection}
                    readOnly={effectiveReadOnly}
                    sessionActions={props.sessionActions}
                    testIdPrefix={testIdPrefix}
                    emptyMessage={null}
                  />
                </SessionListBadgeContext>
              ) : null}
              {deniedProfiles.map(item => (
                <SessionListComputerNote
                  key={`denied:${item.specKey}`}
                  icon={Ban}
                  testId={`${sectionPrefix}-denied`}
                  tone="warning"
                >
                  Access to sessions in {item.name} was denied. Its rows are hidden from this
                  section.
                </SessionListComputerNote>
              ))}
              {uncountedNames.length > 0 && displayCount !== undefined && displayCount > 0 ? (
                <SessionListComputerNote icon={TriangleAlert} testId={`${sectionPrefix}-uncounted`}>
                  Partial counts · Not counted: {uncountedNames.join(", ")}
                </SessionListComputerNote>
              ) : null}
              {failedProfiles.map(item => (
                <ScopedComputerError
                  className="mx-1 mt-1"
                  computerId={item.id}
                  computerName={item.name}
                  key={`failed:${item.specKey}`}
                  onRetry={item.retry}
                />
              ))}
              {!isOfflineBucket ? (
                <SessionListCatalogNavigation
                  catalog={hasProfileFailures ? { ...catalog, failed: false } : catalog}
                />
              ) : null}
            </>
          )}
        </div>
      ) : null}
    </section>
  );
}

const NOOP = () => undefined;

export function OfflineLabelSectionList({
  offlineBuckets,
  groupRef,
  groupTitle,
  containerClass,
  facet,
  props,
}: {
  offlineBuckets: readonly OfflineGroupedLabelBucket[];
  groupRef: SessionLabelRef;
  groupTitle: string;
  containerClass: string;
  facet: SharedLabelFacet | undefined;
  props: SessionListSingleBodyProps;
}) {
  const { view, pinnedSection, embedded = false } = props;
  return (
    <div
      className={containerClass}
      data-session-list-scroll={embedded ? undefined : true}
      data-group-by={`label:${facet?.group?.name_key ?? groupRef.fallbackGroupNameKey ?? "missing"}`}
      aria-label={`Sessions grouped by ${groupTitle}`}
    >
      {pinnedSection}
      {offlineBuckets.length === 0 ? (
        sessionListHasPinnedRows(view) ? null : (
          <p className="px-3 py-8 text-center text-small-body text-muted-foreground">
            No cached matching sessions in {groupTitle}.
          </p>
        )
      ) : (
        offlineBuckets.map(({ bucket, sessions }) => {
          const foldKey = sessionLabelFoldKey("list", groupRef, bucket.foldBucketId);
          const collapsed = view.labelView?.folds[foldKey] === true;
          const offlineCatalog = {
            sessions,
            total: undefined,
            working: undefined,
            needsYou: undefined,
            facets: undefined,
            loading: false,
            placeholder: false,
            loadingMore: false,
            failed: false,
            loadMoreFailed: false,
            hasMore: false,
            paging: false,
            loadMore: NOOP,
            retry: NOOP,
          } as ReturnType<typeof useSessionCatalog>;
          return (
            <SessionListLabelSectionFrame
              key={bucket.key}
              bucket={bucket}
              foldKey={foldKey}
              collapsed={collapsed}
              catalog={offlineCatalog}
              offline
              props={props}
            />
          );
        })
      )}
    </div>
  );
}
