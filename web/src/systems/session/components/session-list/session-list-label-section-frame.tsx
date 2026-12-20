import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { isMultipleLabelGrouping } from "../../lib/session-labels-model";
import { Ban, ChevronDown, ChevronRight, TriangleAlert } from "@compozy/ui/icons";
import { Pill, cn } from "@compozy/ui";

import { ScopedComputerError } from "@/systems/computers";

import { SessionListRowOccurrenceContext } from "../../contexts/session-list-row-occurrence-context-value";
import type { useSessionCatalog } from "../../hooks/use-session-catalog";
import type {
  MultiProfileLabelSourceFailure,
  MultiProfileLabelSourceIssue,
} from "../../hooks/use-session-list-multi-profile-labels";
import { usePublishLabelSectionRows } from "../../hooks/use-session-list-label-section-rows";
import { useSessionListContextThreads } from "../../hooks/use-subagent-context-sessions";
import { labelSectionOccurrenceKey } from "../../lib/session-list-label-occurrence";
import type { SharedLabelFacet } from "../../lib/session-labels-model";
import type { SessionLabelRef } from "../../lib/session-labels-types";
import { sessionListLabelFold } from "../../lib/session-list-label-sections-helpers";
import {
  formatLabelBucketAriaLabel,
  labelBucketEffectiveCount,
  type LabelBucketSpec,
  type OfflineGroupedLabelBucket,
} from "../../lib/session-list-label-buckets";
import { sessionListHasPriorityRows } from "../../lib/session-list-needs-you";
import { SessionListBadgeContext } from "../../lib/session-list-row-badge";
import type { SessionListSingleBodyProps } from "./session-list-body";
import { SessionListComputerNote } from "./session-list-computer-note";
import { SessionListCatalogNavigation } from "./session-list-controls";
import { GroupLoadFailure } from "./session-list-group-note";
import { SessionListSkeleton } from "./session-list-skeleton";
import { SessionListThreadList } from "./session-list-thread-list";

type SessionCatalogModel = ReturnType<typeof useSessionCatalog>;

function deriveLabelSectionMetrics(
  {
    bucket,
    collapsed,
    catalog,
    isOfflineBucket,
    healthyTotal,
    partialTotal,
    failedProfiles,
    deniedProfiles,
    unavailableSpecKeys,
  }: {
    bucket: LabelBucketSpec;
    collapsed: boolean;
    catalog: SessionCatalogModel;
    isOfflineBucket: boolean;
    healthyTotal?: number;
    partialTotal: boolean;
    failedProfiles: readonly MultiProfileLabelSourceFailure[];
    deniedProfiles: readonly MultiProfileLabelSourceIssue[];
    unavailableSpecKeys?: ReadonlySet<string>;
  },
  locale: Locale = getLocale()
) {
  const hasMultiIssues = partialTotal || (unavailableSpecKeys?.size ?? 0) > 0;
  const singleProfileDenied = Boolean(catalog.denied) && deniedProfiles.length === 0;
  const countUnavailable = singleProfileDenied || Boolean(catalog.countUnavailable);
  let displayCount: number | undefined;
  if (isOfflineBucket || countUnavailable) {
    displayCount = undefined;
  } else if (hasMultiIssues) {
    displayCount = labelBucketEffectiveCount(
      bucket,
      unavailableSpecKeys,
      collapsed ? undefined : healthyTotal
    );
  } else if (collapsed) {
    displayCount = bucket.count;
  } else if (!catalog.loading && !catalog.failed && catalog.total !== undefined) {
    displayCount = catalog.total;
  } else {
    displayCount = bucket.count;
  }
  const ariaLabel = formatLabelBucketAriaLabel(
    bucket,
    displayCount,
    hasMultiIssues && displayCount !== undefined,
    locale
  );
  const uncountedNames = [
    ...failedProfiles.map(item => item.name),
    ...deniedProfiles.map(item => item.name),
  ];
  return {
    singleProfileDenied,
    displayCount,
    ariaLabel,
    uncountedNames,
    hasProfileFailures: failedProfiles.length > 0,
    hasProfileDenials: deniedProfiles.length > 0,
  };
}

function SessionListLabelSectionHeader({
  bucket,
  collapsed,
  ariaLabel,
  displayCount,
  testIdPrefix,
  onToggle,
}: {
  bucket: LabelBucketSpec;
  collapsed: boolean;
  ariaLabel: string;
  displayCount: number | undefined;
  testIdPrefix: string;
  onToggle: () => void;
}) {
  const locale = useLocale();

  return (
    <button
      type="button"
      aria-expanded={!collapsed}
      aria-label={ariaLabel}
      onClick={onToggle}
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
      {bucket.archived ? (
        <span className="text-micro text-subtle">{m.session_sidebar_archived({}, { locale })}</span>
      ) : null}
      {displayCount !== undefined ? (
        <span
          data-testid={`${testIdPrefix}-label-section-count-${bucket.testIdSuffix}`}
          className="ml-auto shrink-0 tabular-nums text-subtle"
        >
          {displayCount}
        </span>
      ) : null}
    </button>
  );
}

function SessionListLabelSectionIssueNotes({
  sectionPrefix,
  deniedProfiles,
  failedProfiles,
  uncountedNames,
  displayCount,
  isOfflineBucket,
  hasProfileFailures,
  catalog,
}: {
  sectionPrefix: string;
  deniedProfiles: readonly MultiProfileLabelSourceIssue[];
  failedProfiles: readonly MultiProfileLabelSourceFailure[];
  uncountedNames: readonly string[];
  displayCount: number | undefined;
  isOfflineBucket: boolean;
  hasProfileFailures: boolean;
  catalog: SessionCatalogModel;
}) {
  const locale = useLocale();

  return (
    <>
      {deniedProfiles.map(item => (
        <SessionListComputerNote
          key={`denied:${item.specKey}`}
          icon={Ban}
          testId={`${sectionPrefix}-denied`}
          tone="warning"
        >
          {m.session_sidebar_access_to_sessions_in({}, { locale })} {item.name}{" "}
          {m.session_sidebar_was_denied_its_rows_are_hidden_from_this_2({}, { locale })}
        </SessionListComputerNote>
      ))}
      {uncountedNames.length > 0 && displayCount !== undefined && displayCount > 0 ? (
        <SessionListComputerNote icon={TriangleAlert} testId={`${sectionPrefix}-uncounted`}>
          {m.session_sidebar_partial_counts_not_counted({}, { locale })} {uncountedNames.join(", ")}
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
  );
}

function SessionListLabelSectionBody({
  bucket,
  sectionPrefix,
  catalog,
  props,
  threads,
  effectiveReadOnly,
  isOfflineBucket,
  singleProfileDenied,
  hasProfileDenials,
  hasProfileFailures,
  failedProfiles,
  deniedProfiles,
  uncountedNames,
  displayCount,
}: {
  bucket: LabelBucketSpec;
  sectionPrefix: string;
  catalog: SessionCatalogModel;
  props: SessionListSingleBodyProps;
  threads: ReturnType<typeof useSessionListContextThreads>["threads"];
  effectiveReadOnly: boolean;
  isOfflineBucket: boolean;
  singleProfileDenied: boolean;
  hasProfileDenials: boolean;
  hasProfileFailures: boolean;
  failedProfiles: readonly MultiProfileLabelSourceFailure[];
  deniedProfiles: readonly MultiProfileLabelSourceIssue[];
  uncountedNames: readonly string[];
  displayCount: number | undefined;
}) {
  const locale = useLocale();

  const { view, testIdPrefix } = props;
  if (singleProfileDenied) {
    return (
      <SessionListComputerNote icon={Ban} testId={`${sectionPrefix}-denied`} tone="warning">
        {m.session_sidebar_access_to_sessions_in_this_section_was_denied({}, { locale })}
      </SessionListComputerNote>
    );
  }
  if (catalog.loading && catalog.sessions.length === 0) {
    return <SessionListSkeleton />;
  }
  if (catalog.failed && catalog.sessions.length === 0 && !hasProfileDenials) {
    const onRetry = hasProfileFailures
      ? () => {
          for (const item of failedProfiles) item.retry();
        }
      : catalog.retry;
    return (
      <GroupLoadFailure
        retryTestId={`${testIdPrefix}-label-section-retry-${bucket.testIdSuffix}`}
        onRetry={onRetry}
      />
    );
  }
  const ownerOf = view.aggregate ? view.ownerOf : undefined;
  const rowSelection = props.selection ?? props.bulk?.rowSelection;
  return (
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
      <SessionListLabelSectionIssueNotes
        catalog={catalog}
        deniedProfiles={deniedProfiles}
        displayCount={displayCount}
        failedProfiles={failedProfiles}
        hasProfileFailures={hasProfileFailures}
        isOfflineBucket={isOfflineBucket}
        sectionPrefix={sectionPrefix}
        uncountedNames={uncountedNames}
      />
    </>
  );
}

export function SessionListLabelSectionFrame({
  bucket,
  sectionIndex,
  occurrenceKey = null,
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
  /** Position among the rendered sections; ranks this section's rows in the selection. */
  sectionIndex: number;
  /** Set only in a Multiple label group: every row of the section shares this key. */
  occurrenceKey?: string | null;
  foldKey: string;
  collapsed: boolean;
  catalog: SessionCatalogModel;
  props: SessionListSingleBodyProps;
  offline?: boolean;
  healthyTotal?: number;
  partialTotal?: boolean;
  failedProfiles?: readonly MultiProfileLabelSourceFailure[];
  deniedProfiles?: readonly MultiProfileLabelSourceIssue[];
  unavailableSpecKeys?: ReadonlySet<string>;
}) {
  const locale = useLocale();

  const { view, testIdPrefix, readOnly = false } = props;
  const isOfflineBucket = offline || Boolean(bucket.offline);
  const effectiveReadOnly = readOnly || isOfflineBucket;
  const { listed, threads } = useSessionListContextThreads(catalog.sessions, {
    search: view.search ?? "",
    shelf: view.shelf,
    filtering: view.filtering,
  });
  usePublishLabelSectionRows({
    bucket,
    sectionIndex,
    occurrenceKey,
    collapsed,
    readOnly: effectiveReadOnly,
    listed,
    threads,
    props,
  });

  const metrics = deriveLabelSectionMetrics(
    {
      bucket,
      collapsed,
      catalog,
      isOfflineBucket,
      healthyTotal,
      partialTotal,
      failedProfiles,
      deniedProfiles,
      unavailableSpecKeys,
    },
    locale
  );
  const sectionPrefix = `${testIdPrefix}-label-section-${bucket.testIdSuffix}`;

  return (
    <section className="flex flex-col gap-0.5" data-testid={sectionPrefix}>
      <SessionListLabelSectionHeader
        ariaLabel={metrics.ariaLabel}
        bucket={bucket}
        collapsed={collapsed}
        displayCount={metrics.displayCount}
        onToggle={() => view.toggleLabelFold?.(foldKey, view.foldAll === "collapsed")}
        testIdPrefix={testIdPrefix}
      />

      {!collapsed ? (
        <div className="flex flex-col gap-0.5 pl-1">
          <SessionListRowOccurrenceContext value={occurrenceKey}>
            <SessionListLabelSectionBody
              bucket={bucket}
              catalog={catalog}
              deniedProfiles={deniedProfiles}
              displayCount={metrics.displayCount}
              effectiveReadOnly={effectiveReadOnly}
              failedProfiles={failedProfiles}
              hasProfileDenials={metrics.hasProfileDenials}
              hasProfileFailures={metrics.hasProfileFailures}
              isOfflineBucket={isOfflineBucket}
              props={props}
              sectionPrefix={sectionPrefix}
              singleProfileDenied={metrics.singleProfileDenied}
              threads={threads}
              uncountedNames={metrics.uncountedNames}
            />
          </SessionListRowOccurrenceContext>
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
  const locale = useLocale();

  const { view, pinnedSection, embedded = false } = props;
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
      {offlineBuckets.length === 0 ? (
        sessionListHasPriorityRows(view) ? null : (
          <p className="px-3 py-8 text-center text-small-body text-muted-foreground">
            {m.session_sidebar_no_cached_matching_sessions_in({}, { locale })} {groupTitle}.
          </p>
        )
      ) : (
        offlineBuckets.map(({ bucket, sessions }, index) => {
          const { foldKey, collapsed } = sessionListLabelFold(view, groupRef, bucket.foldBucketId);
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
              sectionIndex={index}
              occurrenceKey={labelSectionOccurrenceKey(
                isMultipleLabelGrouping(groupRef, facet),
                bucket.key
              )}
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
