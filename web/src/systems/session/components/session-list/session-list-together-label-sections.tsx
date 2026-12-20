import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { isMultipleLabelGrouping } from "../../lib/session-labels-model";
import { Ban, ChevronDown, ChevronRight, TriangleAlert } from "@compozy/ui/icons";
import { use } from "react";

import { Button, Pill, cn } from "@compozy/ui";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { SessionListExcludedLabelGroupContext } from "../../contexts/session-list-excluded-label-group-context";
import { SessionListGroupSelectionContext } from "../../contexts/session-list-group-selection-context-value";
import { SessionListRowOccurrenceContext } from "../../contexts/session-list-row-occurrence-context-value";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import { usePublishSessionListGroupRows } from "../../hooks/use-session-list-group-rows";
import { useSessionListTogetherFlatPages } from "../../hooks/use-session-list-together-flat-pages";
import { useSessionListTogetherLabelSections } from "../../hooks/use-session-list-together-label-sections";
import type { SessionRowSelection } from "../../hooks/use-session-selection";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { useSessionListContextThreads } from "../../hooks/use-subagent-context-sessions";
import { sourceCatalogKey, type SharedLabelFacet } from "../../lib/session-labels-model";
import type { SessionLabelRef } from "../../lib/session-labels-types";
import { sessionListLabelFold } from "../../lib/session-list-label-sections-helpers";
import { SessionListComputerContext } from "../../lib/session-list-computer";
import { computerWorkspaceBadgeIdentity } from "../../lib/session-list-computer-filter";
import { sessionListGroupRank } from "../../lib/session-list-group-rows";
import {
  labelSectionOccurrenceKey,
  sessionListOccurrenceSessions,
  sessionListOccurrenceThreadOrder,
} from "../../lib/session-list-label-occurrence";
import { sessionListHasPriorityRows } from "../../lib/session-list-needs-you";
import { SessionListBadgeContext } from "../../lib/session-list-row-badge";
import { buildTogetherComputerMap } from "../../lib/session-list-together";
import {
  formatTogetherBucketAriaLabel,
  togetherBucketEffectiveTotal,
  type TogetherLabelSectionBucket,
} from "../../lib/session-list-together-label-sections";
import { sessionComputerOf } from "../../lib/session-row-ref";
import type { SessionSubagentFolds, SessionThreadFoldSet } from "../../lib/session-sidebar-scope";
import type { SessionThreadBranchChange } from "../../lib/session-thread-branch";
import type { SessionListTarget, SessionPayload } from "../../types";
import { SessionListComputerNote } from "./session-list-computer-note";
import { GroupLoadFailure } from "./session-list-group-note";
import { SessionListRemoteFooter } from "./session-list-remote-body";
import { SessionListSkeleton } from "./session-list-skeleton";
import { SessionListThreadList } from "./session-list-thread-list";

export interface SessionListTogetherLabelSectionsBodyProps {
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  view: SessionListViewModel;
  selection?: SessionRowSelection;
  collapsedThreads: SessionThreadFoldSet;
  subagentThreads: SessionSubagentFolds;
  currentSessionId?: string;
  onThreadBranchChange: SessionThreadBranchChange;
  onSelectSession: (session: SessionListTarget) => void;
  sessionActions: SessionLifecycleActionHandlers;
  testIdPrefix: string;
}

function togetherBadgeResolver(answeredSources: readonly ComputerSessionsSource[], locale: Locale) {
  const namesByComputer = new Map<ComputerId, ReadonlyMap<string, string>>(
    answeredSources.map(source => [
      source.key,
      new Map(source.workspaces.map(workspace => [workspace.id, workspace.name])),
    ])
  );
  return (session: SessionPayload) => {
    const computerId = sessionComputerOf(session) ?? LOCAL_COMPUTER_ID;
    const names = namesByComputer.get(computerId) ?? new Map<string, string>();
    return computerWorkspaceBadgeIdentity(session.workspace_id, names, locale, {
      isRemote: isRemoteComputerId(computerId),
    });
  };
}

const EMPTY_SESSIONS: SessionPayload[] = [];

function SessionListTogetherLabelSection({
  bucket,
  sectionIndex,
  groupRef,
  facet,
  failedSpecKeys,
  props,
}: {
  bucket: TogetherLabelSectionBucket;
  sectionIndex: number;
  groupRef: SessionLabelRef;
  facet: SharedLabelFacet | undefined;
  failedSpecKeys: ReadonlySet<string>;
  props: SessionListTogetherLabelSectionsBodyProps;
}) {
  const locale = useLocale();

  const {
    sources,
    scope,
    view,
    selection,
    collapsedThreads,
    subagentThreads,
    currentSessionId,
    onThreadBranchChange,
    onSelectSession,
    sessionActions,
    testIdPrefix,
  } = props;
  const { foldKey, collapsed } = sessionListLabelFold(view, groupRef, bucket.foldBucketId);

  const sectionView =
    failedSpecKeys.size > 0 && view.labelSources
      ? {
          ...view,
          labelSources: {
            ...view.labelSources,
            sources: view.labelSources.sources.filter(
              item => !failedSpecKeys.has(sourceCatalogKey(item.computerId, item.profileId))
            ),
          },
        }
      : view;

  const {
    answeredSources,
    entries,
    rows: merged,
    initialLoading,
    loadingMore,
    nextToLoad,
    handleLoadMore,
    failed,
    denied,
    unavailableSpecKeys,
  } = useSessionListTogetherFlatPages({
    sources,
    scope,
    view: sectionView,
    labelBucket: {
      key: bucket.key,
      isMissing: bucket.isMissing,
      labelIdBySource: bucket.labelIdBySource,
    },
    enabled: !collapsed,
  });

  const effectiveTotal = togetherBucketEffectiveTotal(bucket, unavailableSpecKeys);
  const ariaLabel = formatTogetherBucketAriaLabel(
    bucket,
    facet,
    sources.length > 1,
    effectiveTotal,
    locale
  );

  const mergedSessions = collapsed ? EMPTY_SESSIONS : merged.map(row => row.session);
  const writable = new Set(sources.flatMap(source => (source.canOperate ? [source.key] : [])));
  const selectable = collapsed
    ? EMPTY_SESSIONS
    : merged.flatMap(row => (writable.has(row.computerId) ? [row.session] : []));
  const contextInput = { search: view.search ?? "", shelf: view.shelf, filtering: view.filtering };
  const { threads: selectionThreads } = useSessionListContextThreads(selectable, contextInput);
  const { threads } = useSessionListContextThreads(mergedSessions, contextInput);
  const groupSelection = use(SessionListGroupSelectionContext);
  // A Multiple group shows a root in each of its labels: each copy selects on its own.
  const occurrenceKey = labelSectionOccurrenceKey(
    isMultipleLabelGrouping(groupRef, facet),
    bucket.key
  );
  usePublishSessionListGroupRows(groupSelection?.rows, `together-label:${bucket.key}`, {
    rank: sessionListGroupRank([sectionIndex]),
    sessions: sessionListOccurrenceSessions(selectable, occurrenceKey),
    visibleOrder: collapsed
      ? []
      : sessionListOccurrenceThreadOrder(selectionThreads, collapsedThreads, occurrenceKey),
    pair: null,
  });

  const computerMap = buildTogetherComputerMap(entries);
  const badgeOf = view.allProjects ? togetherBadgeResolver(answeredSources, locale) : undefined;
  const sectionFooterPrefix = `${testIdPrefix}-label-section-${bucket.sectionTestId}`;
  const uncountedNames = [...failed.map(item => item.name), ...denied.map(item => item.name)];

  const renderBody = () => {
    if (initialLoading && merged.length === 0) {
      return <SessionListSkeleton showLocation={Boolean(badgeOf)} />;
    }
    if (merged.length === 0 && failed.length > 0 && denied.length === 0) {
      return (
        <GroupLoadFailure
          retryTestId={`${sectionFooterPrefix}-retry`}
          onRetry={() => {
            for (const item of failed) item.retry();
          }}
        />
      );
    }
    return (
      <>
        <SessionListComputerContext value={computerMap}>
          <SessionListBadgeContext value={badgeOf}>
            <SessionListRowOccurrenceContext value={occurrenceKey}>
              <SessionListThreadList
                collapsedThreads={collapsedThreads}
                currentSessionId={currentSessionId}
                emptyMessage={null}
                onSelectSession={onSelectSession}
                onThreadBranchChange={onThreadBranchChange}
                ownerOf={view.aggregate ? view.ownerOf : undefined}
                selection={selection}
                sessionActions={sessionActions}
                subagentThreads={subagentThreads}
                testIdPrefix={testIdPrefix}
                threads={threads}
              />
            </SessionListRowOccurrenceContext>
          </SessionListBadgeContext>
        </SessionListComputerContext>
        {denied.map(item => (
          <SessionListComputerNote
            key={`denied:${item.specKey}`}
            icon={Ban}
            testId={`${sectionFooterPrefix}-denied`}
            tone="warning"
          >
            {m.session_sidebar_access_to_sessions_on({}, { locale })} {item.name}{" "}
            {m.session_sidebar_was_denied_its_rows_are_hidden_from_this_2({}, { locale })}
          </SessionListComputerNote>
        ))}
        {uncountedNames.length > 0 && effectiveTotal > 0 ? (
          <SessionListComputerNote icon={TriangleAlert} testId={`${sectionFooterPrefix}-uncounted`}>
            {m.session_sidebar_partial_counts_not_counted({}, { locale })}{" "}
            {uncountedNames.join(", ")}
          </SessionListComputerNote>
        ) : null}
        <SessionListRemoteFooter
          failedComputers={failed}
          hasMore={nextToLoad !== null}
          loadingComputers={[]}
          loadingMore={loadingMore}
          loadMoreLabel={
            nextToLoad
              ? m.session_sidebar_load_more_from_computer_name(
                  { computer_name: nextToLoad.computerName },
                  { locale }
                )
              : undefined
          }
          onLoadMore={handleLoadMore}
          testIdPrefix={sectionFooterPrefix}
        />
      </>
    );
  };

  return (
    <section
      className="flex flex-col gap-0.5"
      data-label-bucket-key={bucket.key}
      data-label-bucket-name={bucket.name}
      data-testid={`${testIdPrefix}-label-section-${bucket.sectionTestId}`}
    >
      <button
        type="button"
        aria-expanded={!collapsed}
        aria-label={ariaLabel}
        onClick={() => view.toggleLabelFold?.(foldKey, view.foldAll === "collapsed")}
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
          <span className="text-micro text-subtle">
            {m.session_sidebar_archived({}, { locale })}
          </span>
        ) : null}
        {bucket.sourceQualification ? (
          <span className="text-micro text-subtle">{bucket.sourceQualification}</span>
        ) : null}
        <span
          className="ml-auto shrink-0 tabular-nums text-subtle"
          data-testid={`${testIdPrefix}-label-section-count-${bucket.sectionTestId}`}
        >
          {effectiveTotal}
        </span>
      </button>

      {!collapsed ? <div className="flex flex-col gap-0.5 pl-1">{renderBody()}</div> : null}
    </section>
  );
}

function shouldShowTogetherLabelEmpty(
  state: ReturnType<typeof useSessionListTogetherLabelSections>,
  view: SessionListViewModel
) {
  return (
    state.buckets.length === 0 &&
    state.connectingComputers.length === 0 &&
    state.failedComputers.length === 0 &&
    state.deniedHeadNames.length === 0 &&
    state.failedHeadNames.length === 0 &&
    !sessionListHasPriorityRows(view)
  );
}

function collectExcludedLabelGroupIds(
  state: ReturnType<typeof useSessionListTogetherLabelSections>
): Set<string> {
  const excluded = new Set<string>(state.groupRef ? [state.groupRef.id] : []);
  if (state.facet) {
    for (const sourceFacet of state.facet.bySource.values()) {
      if (sourceFacet.group?.id) excluded.add(sourceFacet.group.id);
    }
  }
  return excluded;
}

function TogetherLabelSectionNotes({
  state,
  testIdPrefix,
}: {
  state: ReturnType<typeof useSessionListTogetherLabelSections>;
  testIdPrefix: string;
}) {
  const locale = useLocale();

  return (
    <>
      {state.deniedHeadNames.map(name => (
        <SessionListComputerNote
          key={`denied:${name}`}
          icon={Ban}
          testId={`${testIdPrefix}-label-head-denied`}
          tone="warning"
        >
          {m.session_sidebar_access_to_sessions_on({}, { locale })} {name}{" "}
          {m.session_sidebar_was_denied_its_rows_are_hidden_from_this({}, { locale })}
        </SessionListComputerNote>
      ))}
      {state.failedHeadNames.length > 0 && state.buckets.length > 0 ? (
        <SessionListComputerNote
          icon={TriangleAlert}
          testId={`${testIdPrefix}-label-head-uncounted`}
        >
          {m.session_sidebar_partial_counts_not_counted({}, { locale })}{" "}
          {state.failedHeadNames.join(", ")}
        </SessionListComputerNote>
      ) : null}
    </>
  );
}

/**
 * Together List grouped by a named label group (`#78`, `_uiux.md` §E/H, UT-009):
 * renders shared sections in local-first + remote-registry order, used archived buckets with
 * source identity, and one final `No {group}` section with exact summed totals, independent
 * per-section folds, and independent per-section pagination via `useSessionListTogetherFlatPages`.
 */
export function SessionListTogetherLabelSectionsBody(
  props: SessionListTogetherLabelSectionsBodyProps
) {
  const locale = useLocale();

  const { sources, scope, view, testIdPrefix } = props;
  const state = useSessionListTogetherLabelSections({ sources, scope, view });

  if (!state.groupRef || !view.labelSources) return null;

  if (state.invalidation.invalid) {
    return (
      <div
        role="status"
        data-testid={`${testIdPrefix}-label-group-invalid`}
        className="flex items-center justify-between gap-2 rounded-md border border-line bg-surface-2 px-3 py-2 text-eyebrow text-fg-2"
      >
        <span>
          {state.invalidation.reason ??
            m.session_sidebar_this_label_group_is_no_longer_available_for({}, { locale })}
        </span>
        <Button
          size="xs"
          variant="outline"
          onClick={() => view.setLabelView?.({ ...view.labelView!, groupBy: null })}
        >
          {m.session_sidebar_restore_grouping({}, { locale })}
        </Button>
      </div>
    );
  }

  if (state.loading) {
    return <SessionListSkeleton showLocation={Boolean(view.allProjects)} />;
  }

  if (state.allHeadsFailed) {
    return (
      <GroupLoadFailure
        retryTestId={`${testIdPrefix}-label-groups-retry`}
        onRetry={state.retryAllHeads}
      />
    );
  }

  const showEmpty = shouldShowTogetherLabelEmpty(state, view);
  const excludedGroupIds = collectExcludedLabelGroupIds(state);

  return (
    <SessionListExcludedLabelGroupContext value={excludedGroupIds}>
      <div
        className="flex flex-col gap-1"
        data-group-by={state.facet?.group ? `label:${state.facet.group.name_key}` : "label"}
        data-testid={`${testIdPrefix}-together-label-sections`}
        aria-label={m.session_sidebar_sessions_grouped_by_group_title(
          { group_title: state.groupTitle },
          { locale }
        )}
      >
        {showEmpty ? (
          <p className="px-3 py-8 text-center text-small-body text-muted-foreground">
            {m.session_sidebar_no_matching_sessions_in({}, { locale })} {state.groupTitle}.
          </p>
        ) : (
          state.buckets.map((bucket, index) => (
            <SessionListTogetherLabelSection
              key={bucket.key}
              bucket={bucket}
              sectionIndex={index}
              groupRef={state.groupRef!}
              facet={state.facet}
              failedSpecKeys={state.failedSpecKeys}
              props={props}
            />
          ))
        )}
        <TogetherLabelSectionNotes state={state} testIdPrefix={testIdPrefix} />
        <SessionListRemoteFooter
          failedComputers={state.failedComputers}
          hasMore={false}
          loadingComputers={state.connectingComputers}
          loadingMore={false}
          onLoadMore={() => undefined}
          testIdPrefix={testIdPrefix}
        />
      </div>
    </SessionListExcludedLabelGroupContext>
  );
}
