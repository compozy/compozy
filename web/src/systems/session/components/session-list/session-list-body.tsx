import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { cn } from "@compozy/ui";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { emptyForScope, type ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import {
  SessionListGroupSelectionContext,
  type SessionListGroupSelection,
} from "../../contexts/session-list-group-selection-context-value";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { useSessionListBulkSelection } from "../../hooks/use-session-list-bulk-selection";
import type { SessionSelectionDrag } from "../../hooks/use-session-list-dnd";
import type {
  SessionFolderDialogState,
  useSessionListFolderLayout,
} from "../../hooks/use-session-list-folder-layout";
import type { SessionRowSelection } from "../../hooks/use-session-selection";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import type { SessionCreateOpenOptions } from "../../lib/session-create-target";
import { sessionListHasPriorityRows } from "../../lib/session-list-needs-you";
import type { SessionListComputerLayout } from "../../lib/session-list-preferences";
import { SessionListBadgeContext } from "../../lib/session-list-row-badge";
import { sessionListShelfNoun } from "../../lib/session-list-shelf";
import type { buildSessionListThreads } from "../../lib/session-list-threads";
import type { SessionThreadFoldSet, SessionSubagentFolds } from "../../lib/session-sidebar-scope";
import type { SessionThreadBranchChange } from "../../lib/session-thread-branch";
import type { SessionListTarget, WorkspaceFolderPayload } from "../../types";
import { SessionListComputerBody } from "./session-list-computer-body";
import {
  SessionListTogetherFlatBody,
  SessionListTogetherProfileGroups,
  SessionListTogetherProjectGroups,
} from "./session-list-computer-groups";
import { SessionListComputerSection } from "./session-list-computer-section";
import { SessionListCatalogNavigation } from "./session-list-controls";
import { SessionListGroups } from "./session-list-groups";
import { SessionListLabelSectionsBody } from "./session-list-label-sections";
import { SessionListNoMatch } from "./session-list-search";
import { SessionListSections } from "./session-list-sections";
import { SessionListSkeleton } from "./session-list-skeleton";
import { SessionListThreadList } from "./session-list-thread-list";
import {
  collectTogetherFooterExclusions,
  summarizeLabelSourceHealth,
} from "../../lib/session-label-source-health";
import { computerFilterParams } from "../../lib/session-list-filter";
import { SessionLabelSourceNotices } from "../session-labels/session-label-source-notices";
import { SessionListTogetherLabelSectionsBody } from "./session-list-together-label-sections";

type SessionListFolderLayoutModel = ReturnType<typeof useSessionListFolderLayout>;

/**
 * Say what is empty AND for whom: an operator in Marketing needs to know the
 * list is empty in Marketing, not on the machine (US-009.EC-3). A text that
 * finds nothing is named instead, once its own answer is on screen.
 */
function emptySessionListMessage(
  search: string,
  view: SessionListViewModel,
  locale: Locale
): ReactNode {
  if (sessionListHasPriorityRows(view)) return null;
  if (search !== "")
    return view.catalog?.placeholder ? null : (
      <SessionListNoMatch search={view.search ?? search} shelf={view.shelf} />
    );
  return `${emptyForScope(sessionListShelfNoun(view.shelf, locale), view.scopeLabel, locale)}.`;
}

export interface SessionListSingleBodyProps {
  pinnedSection: ReactNode;
  /** The way from a shelf's search to every session, last in the list; absent when embedded. */
  searchAll?: ReactNode;
  view: SessionListViewModel;
  threads: ReturnType<typeof buildSessionListThreads>;
  folders: SessionListFolderLayoutModel;
  bulk?: ReturnType<typeof useSessionListBulkSelection>;
  selection?: SessionRowSelection;
  selectionDrag?: SessionSelectionDrag;
  groupSelection?: SessionListGroupSelection;
  rankPrefix?: readonly number[];
  filtering: boolean;
  normalizedFilter: string;
  collapsedThreads: SessionThreadFoldSet;
  subagentThreads: SessionSubagentFolds;
  currentSessionId?: string;
  onThreadBranchChange: SessionThreadBranchChange;
  onSelectSession: (session: SessionListTarget) => void;
  onNewSession: (options?: SessionCreateOpenOptions) => void;
  onProjectFolderDialog: (state: SessionFolderDialogState<WorkspaceFolderPayload>) => void;
  sessionActions: SessionLifecycleActionHandlers;
  testIdPrefix: string;
  /** When true, omits the outer scroll container (used inside a computer section). */
  embedded?: boolean;
  readOnly?: boolean;
}

function singleBodyScrollClass(embedded: boolean): string {
  return embedded
    ? "flex flex-col gap-1"
    : "flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto scroll-pt-10 px-2";
}

function SessionListGroupedBody(props: SessionListSingleBodyProps) {
  const { view, groupSelection, pinnedSection, embedded = false } = props;
  const groupTree = (
    <SessionListGroups
      view={view}
      filtering={props.filtering}
      collapsedThreads={props.collapsedThreads}
      subagentThreads={props.subagentThreads}
      currentSessionId={props.currentSessionId}
      onThreadBranchChange={props.onThreadBranchChange}
      onSelectSession={props.onSelectSession}
      onNewSession={props.onNewSession}
      sessionActions={props.sessionActions}
      testIdPrefix={props.testIdPrefix}
      onProjectFolderDialog={props.onProjectFolderDialog}
      rankPrefix={props.rankPrefix}
    />
  );
  return (
    <div
      className={singleBodyScrollClass(embedded)}
      data-session-list-scroll={embedded ? undefined : true}
      data-group-by={view.groupBy}
    >
      {pinnedSection}
      {groupSelection ? (
        <SessionListGroupSelectionContext value={groupSelection}>
          {groupTree}
        </SessionListGroupSelectionContext>
      ) : (
        groupTree
      )}
      {props.searchAll}
    </div>
  );
}

function SessionListSectionsBody(props: SessionListSingleBodyProps) {
  const locale = useLocale();

  const { view, folders, pinnedSection, embedded = false } = props;
  const { layout, sections } = folders;
  if (!sections || !layout) return null;
  if (view.catalog?.loading && !view.partitions) return <SessionListSkeleton />;
  const rowSelection = props.selection ?? props.bulk?.rowSelection;
  const rowDrag = props.selectionDrag ?? props.bulk?.drag;
  return (
    <div
      className={singleBodyScrollClass(embedded)}
      data-session-list-scroll={embedded ? undefined : true}
      aria-busy={view.catalog?.placeholder || undefined}
    >
      {pinnedSection}
      <SessionListSections
        sections={sections}
        partitions={view.partitions}
        layout={layout}
        dnd={folders.dnd}
        selectionDrag={rowDrag}
        orderable={folders.orderable}
        filtering={props.filtering}
        collapsedThreads={props.collapsedThreads}
        subagentThreads={props.subagentThreads}
        collapsedFolders={folders.collapsedFolders}
        currentSessionId={props.currentSessionId}
        onThreadBranchChange={props.onThreadBranchChange}
        onToggleFolder={folders.toggleFolder}
        onSelectSession={session => {
          if (view.partitions || !view.catalog?.placeholder) props.onSelectSession(session);
        }}
        onNewSessionInFolder={folderId => props.onNewSession({ folderId })}
        onFolderDialog={folders.setDialog}
        selection={rowSelection}
        sessionActions={props.sessionActions}
        testIdPrefix={props.testIdPrefix}
        emptyMessage={emptySessionListMessage(props.normalizedFilter, view, locale)}
      />
      {view.catalog && !view.partitions ? (
        <SessionListCatalogNavigation catalog={view.catalog} />
      ) : null}
      {props.searchAll}
    </div>
  );
}

function SessionListFlatBody(props: SessionListSingleBodyProps) {
  const locale = useLocale();

  const { view, pinnedSection, embedded = false, readOnly = false } = props;
  if (view.catalog?.loading) return <SessionListSkeleton showLocation={Boolean(view.badgeOf)} />;
  const ownerOf = view.aggregate ? view.ownerOf : undefined;
  const rowSelection = props.selection ?? props.bulk?.rowSelection;
  return (
    <div
      className={singleBodyScrollClass(embedded)}
      data-session-list-scroll={embedded ? undefined : true}
      aria-busy={view.catalog?.placeholder || undefined}
    >
      {pinnedSection}
      <SessionListBadgeContext value={view.badgeOf}>
        <SessionListThreadList
          threads={props.threads}
          collapsedThreads={props.collapsedThreads}
          subagentThreads={props.subagentThreads}
          currentSessionId={props.currentSessionId}
          ownerOf={ownerOf}
          onThreadBranchChange={props.onThreadBranchChange}
          onSelectSession={session => {
            if (!view.catalog?.placeholder) props.onSelectSession(session);
          }}
          selection={readOnly ? undefined : rowSelection}
          readOnly={readOnly}
          sessionActions={props.sessionActions}
          testIdPrefix={props.testIdPrefix}
          emptyMessage={emptySessionListMessage(props.normalizedFilter, view, locale)}
        />
      </SessionListBadgeContext>
      {view.catalog ? <SessionListCatalogNavigation catalog={view.catalog} /> : null}
      {props.searchAll}
    </div>
  );
}

/** One daemon's list body: label-sectioned, grouped, folder-sectioned, or flat. */
export function SessionListSingleBody(props: SessionListSingleBodyProps) {
  const labelHealth = summarizeLabelSourceHealth({
    labelSources: props.view.labelSources,
    labelView: props.view.labelView,
    mode: "list",
    computerId: props.view.computerId ?? LOCAL_COMPUTER_ID,
  });
  const body = props.view.labelView?.groupBy ? (
    <SessionListLabelSectionsBody {...props} />
  ) : props.view.groupBy !== "none" ? (
    <SessionListGroupedBody {...props} />
  ) : props.folders.sections && props.folders.layout && !props.readOnly ? (
    <SessionListSectionsBody {...props} />
  ) : (
    <SessionListFlatBody {...props} />
  );
  if (!labelHealth.active) return body;
  return (
    <>
      <SessionLabelSourceNotices health={labelHealth} testIdPrefix={props.testIdPrefix} />
      {body}
    </>
  );
}

export interface SessionListMultiComputerBodyProps {
  pinnedSection: ReactNode;
  searchAll?: ReactNode;
  sources: readonly ComputerSessionsSource[];
  /** When set, renders this single computer with no section header (`F8`). */
  scopedSource: ComputerSessionsSource | null;
  computersLayout: SessionListComputerLayout;
  scope: DataScope | null;
  localLens?: ProfileScopeParams;
  search: string;
  view: SessionListViewModel;
  bulk: ReturnType<typeof useSessionListBulkSelection>;
  groupSelection: SessionListGroupSelection;
  filtering: boolean;
  collapsedThreads: SessionThreadFoldSet;
  subagentThreads: SessionSubagentFolds;
  currentSessionId?: string;
  onThreadBranchChange: SessionThreadBranchChange;
  onSelectSession: (session: SessionListTarget) => void;
  onNewSession: (options?: SessionCreateOpenOptions) => void;
  projectFolderDialog?: SessionFolderDialogState<WorkspaceFolderPayload>;
  onProjectFolderDialog: (state: SessionFolderDialogState<WorkspaceFolderPayload>) => void;
  sessionActions: SessionLifecycleActionHandlers;
  testIdPrefix: string;
  onOpenComputerDetails?: (computerId: string) => void;
}

function SessionListMultiComputerContent(
  props: SessionListMultiComputerBodyProps & { emptyMessage: ReactNode }
) {
  const {
    sources,
    scopedSource,
    computersLayout,
    scope,
    localLens,
    search,
    view,
    bulk,
    filtering,
    collapsedThreads,
    subagentThreads,
    currentSessionId,
    onThreadBranchChange,
    onSelectSession,
    onNewSession,
    projectFolderDialog,
    onProjectFolderDialog,
    sessionActions,
    testIdPrefix,
    onOpenComputerDetails,
    emptyMessage,
  } = props;

  if (scopedSource) {
    return (
      <SessionListComputerBody
        collapsedThreads={collapsedThreads}
        currentSessionId={currentSessionId}
        onNewSession={onNewSession}
        onOpenComputerDetails={onOpenComputerDetails}
        onProjectFolderDialogChange={onProjectFolderDialog}
        onSelectSession={onSelectSession}
        onThreadBranchChange={onThreadBranchChange}
        projectFolderDialog={projectFolderDialog}
        scoped
        search={search}
        sectionRank={0}
        sessionActions={sessionActions}
        source={scopedSource}
        subagentThreads={subagentThreads}
        testIdPrefix={testIdPrefix}
        worktreeId={view.worktreeId}
        labelSources={view.labelSources}
      />
    );
  }
  if (computersLayout === "separate") {
    return sources.map((source, index) => (
      <SessionListComputerSection
        collapsedThreads={collapsedThreads}
        currentSessionId={currentSessionId}
        groupBy={view.labelView?.groupBy ? "none" : view.groupBy}
        key={source.key}
        localLens={localLens}
        onNewSession={onNewSession}
        onOpenComputerDetails={onOpenComputerDetails}
        onSelectSession={onSelectSession}
        onThreadBranchChange={onThreadBranchChange}
        scope={scope}
        search={search}
        sectionRank={index}
        sessionActions={sessionActions}
        shelf={view.shelf}
        showAutomation={view.listFilters.automation}
        filterParams={computerFilterParams(view, source.isLocal)}
        source={source}
        subagentThreads={subagentThreads}
        testIdPrefix={testIdPrefix}
        worktreeId={view.worktreeId}
        labelSources={view.labelSources}
        labelView={view.labelView}
      />
    ));
  }
  if (view.labelView?.groupBy) {
    return (
      <SessionListTogetherLabelSectionsBody
        collapsedThreads={collapsedThreads}
        currentSessionId={currentSessionId}
        onSelectSession={onSelectSession}
        onThreadBranchChange={onThreadBranchChange}
        scope={scope}
        selection={bulk.rowSelection}
        sessionActions={sessionActions}
        sources={sources}
        subagentThreads={subagentThreads}
        testIdPrefix={testIdPrefix}
        view={view}
      />
    );
  }
  if (view.groupBy === "project") {
    return (
      <SessionListTogetherProjectGroups
        collapsedThreads={collapsedThreads}
        currentSessionId={currentSessionId}
        emptyMessage={emptyMessage}
        filtering={filtering}
        onNewSession={onNewSession}
        onSelectSession={onSelectSession}
        onThreadBranchChange={onThreadBranchChange}
        sessionActions={sessionActions}
        sources={sources}
        subagentThreads={subagentThreads}
        testIdPrefix={testIdPrefix}
        view={view}
      />
    );
  }
  if (view.groupBy === "profile") {
    return (
      <SessionListTogetherProfileGroups
        collapsedThreads={collapsedThreads}
        currentSessionId={currentSessionId}
        emptyMessage={emptyMessage}
        filtering={filtering}
        onNewSession={onNewSession}
        onSelectSession={onSelectSession}
        onThreadBranchChange={onThreadBranchChange}
        scope={scope}
        sessionActions={sessionActions}
        sources={sources}
        subagentThreads={subagentThreads}
        testIdPrefix={testIdPrefix}
        view={view}
      />
    );
  }
  return (
    <SessionListTogetherFlatBody
      collapsedThreads={collapsedThreads}
      currentSessionId={currentSessionId}
      emptyMessage={emptyMessage}
      filtering={filtering}
      onSelectSession={onSelectSession}
      onThreadBranchChange={onThreadBranchChange}
      scope={scope}
      selection={bulk.rowSelection}
      sessionActions={sessionActions}
      sources={sources}
      subagentThreads={subagentThreads}
      testIdPrefix={testIdPrefix}
      view={view}
    />
  );
}

/**
 * Multi-computer body switching cleanly across Scoped (`F8`), Separate (`F7`),
 * and Together (`F6`) without duplicating list primitives.
 */
export function SessionListMultiComputerBody(props: SessionListMultiComputerBodyProps) {
  const locale = useLocale();

  const {
    pinnedSection,
    sources,
    scopedSource,
    computersLayout,
    view,
    groupSelection,
    testIdPrefix,
  } = props;
  const separate = scopedSource === null && computersLayout === "separate";
  const together = scopedSource === null && computersLayout === "together";
  const emptyMessage = emptySessionListMessage(props.search.trim(), view, locale);
  const togetherLabelHealth = together
    ? summarizeLabelSourceHealth({
        labelSources: view.labelSources,
        labelView: view.labelView,
        mode: "list",
      })
    : null;
  const { footerFailedIds, footerLoadingIds, footerUncountedNames } =
    collectTogetherFooterExclusions(together, sources);

  return (
    <div
      className={cn(
        "flex min-h-0 flex-1 flex-col overflow-y-auto scroll-pt-10 px-2 pb-2",
        separate ? "[&>section+section]:border-t [&>section+section]:border-line" : "gap-1"
      )}
      data-computer-layout={scopedSource ? "scoped" : computersLayout}
      data-group-by={view.groupBy}
      data-session-list-scroll
    >
      {pinnedSection}
      {togetherLabelHealth ? (
        <SessionLabelSourceNotices
          excludeFailedComputerIds={footerFailedIds}
          excludeLoadingComputerIds={footerLoadingIds}
          excludeUncountedNames={footerUncountedNames}
          health={togetherLabelHealth}
          testIdPrefix={testIdPrefix}
        />
      ) : null}
      <SessionListGroupSelectionContext value={groupSelection}>
        <SessionListMultiComputerContent {...props} emptyMessage={emptyMessage} />
      </SessionListGroupSelectionContext>
      {separate && emptyMessage !== null && props.search.trim() !== "" ? (
        // Each computer leaves the search by itself: the words show when no section is left.
        <SessionListNoMatch
          className="[section~&]:hidden"
          search={props.search}
          shelf={view.shelf}
        />
      ) : null}
      {props.searchAll}
    </div>
  );
}
