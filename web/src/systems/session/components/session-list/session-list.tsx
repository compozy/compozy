import { useSelector } from "@xstate/store-react";
import type { ReactNode } from "react";

import { SearchInput } from "@compozy/ui";

import { useWorktreeScopeId } from "@/hooks/use-window-scope";
import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { useComputers } from "@/systems/computers";

import { SessionMenuOpenContext } from "../../contexts/session-menu-open-context-value";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import { useSessionListComputers } from "../../hooks/use-session-list-computers";
import { useSessionListFolderLayout } from "../../hooks/use-session-list-folder-layout";
import { useSessionListSearch } from "../../hooks/use-session-list-local-state";
import { useSessionListContent } from "../../hooks/use-session-list-reveal-current";
import { useSessionListSelection } from "../../hooks/use-session-list-selection";
import {
  resolveSessionWindowOrder,
  sessionSidebarStore,
} from "../../hooks/use-session-sidebar-state";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import type { SessionCreateOpenOptions } from "../../lib/session-create-target";
import { sessionListPinnedToggleCount } from "../../lib/session-list-pinned";
import { buildSessionListThreads, countThreadSessions } from "../../lib/session-list-threads";
import { SESSION_LIST_NEW_FOLDER_MULTI_COMPUTER_NOTE } from "../../lib/session-list-view-helpers";
import { DEFAULT_SESSION_LIST_FILTERS } from "../../lib/session-list-filter";
import { SessionListLookContext } from "../../lib/session-list-look";
import { sessionThreadFolds } from "../../lib/session-sidebar-scope";
import type { SessionThreadBranchChange } from "../../lib/session-thread-branch";
import type { SessionListTarget, SessionPayload } from "../../types";
import { AlwaysOnListTop } from "../always-on/always-on-list-top";
import { ArchivedCleanup } from "./archived-cleanup";
import { SessionListLocalDialogs } from "./session-list-local-dialogs";
import { SessionListMultiComputerBody, SessionListSingleBody } from "./session-list-body";
import { SessionListControls } from "./session-list-controls";
import { SessionListFilterChipsRow, SessionListFilterEmpty } from "./session-list-filter";
import { listComputerCounts } from "./session-list-computer-counts";
import { SessionListPinned } from "./session-list-pinned";
import {
  SessionListOfflineNotice,
  SessionListScopeRemovedNotice,
} from "./session-list-scope-notice";
import { SessionListSelectionFolders } from "./session-list-selection-folders";
import { SessionListStatus } from "./session-list-status";
import { SessionListSubagentActionsHost } from "./session-list-subagent-actions";
import { SessionListTotals } from "./session-list-totals";

export interface SessionListProps {
  sessions: readonly SessionPayload[];
  disconnected: boolean;
  collapsedThreadIds: readonly string[];
  subagentThreadIds: readonly string[];
  currentSessionId?: string;
  /** The session on screen; a subagent session is revealed under its parent row. */
  revealedSession?: SessionPayload | null;
  /** Breadth, order, grouping, and the flat catalog or the Group-by groups. */
  view: SessionListViewModel;
  onThreadBranchChange: SessionThreadBranchChange;
  onSelectSession: (session: SessionListTarget) => void;
  /** Opens session creation; `folderId` files the new session into that folder. */
  onNewSession: (options?: SessionCreateOpenOptions) => void;
  sessionActions: SessionLifecycleActionHandlers;
  testIdPrefix: string;
  /** Rendered above the controls (the modal's eyebrow + close chrome). */
  header?: (visibleCount: number | null) => ReactNode;
  /** Optional notice rendered between the search bar and rows (`F8` offline/removed scope). */
  scopeNotice?: ReactNode;
  /** Opens computer details in Settings when an incompatible computer shows Details (`S6`). */
  onOpenComputerDetails?: (computerId: string) => void;
}

type MultiComputerListState = ReturnType<typeof useSessionListComputers>;

function resolveToolbarNewFolder(input: {
  multiComputerVisible: boolean;
  scopedRemoteSource: ComputerSessionsSource | null;
  view: SessionListViewModel;
  hasSessionLayout: boolean;
  hasProjectLayout: boolean;
  openSessionFolder: () => void;
  openProjectFolder: () => void;
}): { onNewFolder?: () => void; newFolderUnavailable: string | null } {
  const {
    multiComputerVisible,
    scopedRemoteSource,
    view,
    hasSessionLayout,
    hasProjectLayout,
    openSessionFolder,
    openProjectFolder,
  } = input;
  if (multiComputerVisible) {
    return {
      onNewFolder: undefined,
      newFolderUnavailable: SESSION_LIST_NEW_FOLDER_MULTI_COMPUTER_NOTE,
    };
  }
  if (scopedRemoteSource) {
    const operable = scopedRemoteSource.canOperate && scopedRemoteSource.read === "ok";
    if (operable && view.groupBy === "project" && view.allProjects) {
      return { onNewFolder: openProjectFolder, newFolderUnavailable: null };
    }
    return {
      onNewFolder: undefined,
      newFolderUnavailable: operable
        ? "Group by Project to add folders."
        : "Folders aren't available on this computer right now.",
    };
  }
  const onNewFolder = hasSessionLayout
    ? openSessionFolder
    : hasProjectLayout
      ? openProjectFolder
      : undefined;
  return { onNewFolder, newFolderUnavailable: onNewFolder ? null : view.newFolderUnavailable };
}

function resolveScopeNotice(multi: MultiComputerListState | null, testIdPrefix: string): ReactNode {
  if (!multi) return null;
  if (multi.computerScopeState.removedName) {
    return (
      <SessionListScopeRemovedNotice
        name={multi.computerScopeState.removedName}
        onDismiss={multi.computerScopeState.dismissRemovedNotice}
        testIdPrefix={testIdPrefix}
      />
    );
  }
  if (multi.scopedOfflineComputer) {
    const offlineComputer = multi.scopedOfflineComputer;
    return (
      <SessionListOfflineNotice
        computer={offlineComputer}
        onReconnect={() => multi.reconnectScopedComputer(offlineComputer.id)}
        reconnecting={multi.reconnectingScoped}
        testIdPrefix={testIdPrefix}
      />
    );
  }
  return null;
}

/**
 * Shared sessions catalog body for the topbar breadth: one flat list of
 * provenance threads, Group-by groups, or multi-computer sections (`F6`–`F9`).
 * When no remote computers are enabled, avoids mounting multi-computer hooks so
 * local-only windows issue zero extra workspace/profile/computer reads (`N6`).
 */
export function SessionList(props: SessionListProps) {
  const { canRead, enabledComputers } = useComputers({ passive: true });
  const scopeId = useWorktreeScopeId();
  const windowComputerScope = useSelector(
    sessionSidebarStore,
    snapshot => resolveSessionWindowOrder(snapshot.context.byScope, scopeId).computerScope
  );
  const needsComputers = (canRead && enabledComputers.length > 0) || windowComputerScope !== "all";
  if (!needsComputers) return <SessionListCore {...props} multi={null} />;
  return <SessionListWithComputers {...props} />;
}

function SessionListWithComputers(props: SessionListProps) {
  const multi = useSessionListComputers(props.view);
  return <SessionListCore {...props} multi={multi} />;
}

function SessionListCore({
  sessions,
  disconnected,
  collapsedThreadIds,
  subagentThreadIds,
  currentSessionId,
  revealedSession,
  view,
  onThreadBranchChange,
  onSelectSession,
  onNewSession,
  sessionActions: hostActions,
  testIdPrefix,
  header,
  scopeNotice,
  onOpenComputerDetails,
  multi,
}: SessionListProps & { multi: MultiComputerListState | null }) {
  const { contentRef, sessionActions, announcement } = useSessionListContent(
    hostActions,
    testIdPrefix,
    currentSessionId
  );
  const {
    activeSearch,
    listed,
    normalizedFilter,
    projectFolderDialog,
    setFilter,
    setProjectFolderDialog,
    threads,
  } = useSessionListSearch(view, sessions, revealedSession);
  const projectLayout = view.projectFolders?.layout;
  const grouped = view.groupBy !== "none";
  // The read the Pinned rows, the toolbar count and the header count all share: every computer's
  // pins where several are in view, else the list's own.
  const pinnedRead = multi?.multiComputerPinned ?? view.pinned;
  const visibleCount = sessionListVisibleCount(view, pinnedRead, threads, normalizedFilter);
  const filtering = normalizedFilter !== "";
  const { collapsedThreads, subagentThreads } = sessionThreadFolds({
    collapsedThreadIds,
    openThreadIds: view.openThreadIds,
    subagentThreadIds,
    foldAll: view.foldAll,
    filtering,
    archive: view.shelf === "archive",
    contextOpen: view.filtering,
    currentRowKey: currentSessionId,
  });

  const {
    multiComputerVisible,
    scopedRemoteSource,
    computersLayout,
    isRemoteOrMulti,
    toolbarComputer,
    showAlwaysOnTop,
    computerLayoutOption,
  } = listComputerControls(multi, view);

  const pinnedShelf = view.shelf === "pinned";
  const facetsMatchNothing =
    view.filtering && !pinnedShelf && !isRemoteOrMulti && visibleCount === 0 && !listLoading(view);
  const pinnedSection = (
    <SessionListPinned
      view={view}
      pinnedOverride={multi?.multiComputerPinned}
      filtering={filtering}
      collapsedThreads={collapsedThreads}
      subagentThreads={subagentThreads}
      currentSessionId={currentSessionId}
      onThreadBranchChange={onThreadBranchChange}
      onSelectSession={onSelectSession}
      sessionActions={sessionActions}
      testIdPrefix={testIdPrefix}
      shelf={pinnedShelf}
    />
  );
  const folders = useSessionListFolderLayout(view, threads, filtering);
  const { layout } = folders;
  const { bulk, groupSelection, subagentActions } = useSessionListSelection({
    selectionKey: view.selectionKey,
    shelf: view.shelf,
    grouped: grouped || isRemoteOrMulti,
    sessions: listed,
    visibleThreads: folders.visibleThreads,
    collapsedThreads,
    layout,
    sessionActions,
  });

  const toolbarNewSession = () => openToolbarSession(onNewSession, toolbarComputer);

  const toolbarNewFolder = resolveToolbarNewFolder({
    multiComputerVisible,
    scopedRemoteSource,
    view,
    hasSessionLayout: layout !== undefined,
    hasProjectLayout: projectLayout !== undefined,
    openSessionFolder: () => folders.setDialog({ kind: "create" }),
    openProjectFolder: () => setProjectFolderDialog({ kind: "create" }),
  });

  const { effectiveTotals, effectiveLaterCount } = listComputerCounts(
    view,
    multi,
    scopedRemoteSource
  );

  return (
    <SessionMenuOpenContext value={onSelectSession}>
      <SessionListLookContext
        value={{ archive: view.shelf === "archive", filtering: view.filtering }}
      >
        <SessionListSubagentActionsHost actions={subagentActions}>
          <div
            className="flex min-h-0 flex-1 flex-col"
            data-testid={`${testIdPrefix}-content`}
            onKeyDown={bulk.onKeyDown}
            ref={contentRef}
          >
            <span role="status" aria-live="polite" className="sr-only">
              {announcement}
            </span>
            {header?.(visibleCount)}
            <SessionListControls
              archiveStoppedDisabled={multiComputerVisible}
              archiveStoppedSource={scopedRemoteSource}
              bulk={bulk}
              computerLayout={computerLayoutOption}
              disableAlwaysOnCreate={isRemoteOrMulti}
              laterCount={effectiveLaterCount}
              pinnedCount={sessionListPinnedToggleCount(pinnedRead, filtering)}
              view={view}
              onNewSession={toolbarNewSession}
              {...toolbarNewFolder}
              testIdPrefix={testIdPrefix}
            />
            <div className="px-3 pb-1.5">
              <SearchInput
                value={activeSearch}
                onChange={view.setSearch ?? setFilter}
                placeholder="Filter sessions…"
                aria-label="Filter sessions"
                containerClassName="min-w-0"
              />
            </div>
            <SessionListFilterChipsRow testIdPrefix={testIdPrefix} view={view} />
            {scopeNotice ?? resolveScopeNotice(multi, testIdPrefix)}
            {showAlwaysOnTop ? (
              <AlwaysOnListTop
                currentSessionId={currentSessionId}
                groupBy={view.groupBy}
                onOpenSession={onSelectSession}
                workspaceId={view.focusedWorkspaceId}
              />
            ) : null}
            <SessionListStatus disconnected={disconnected} view={view} />
            {facetsMatchNothing ? (
              <SessionListFilterEmpty
                onClear={() => view.setListFilters(DEFAULT_SESSION_LIST_FILTERS)}
                testIdPrefix={testIdPrefix}
              />
            ) : pinnedShelf ? (
              // The Pinned shelf lists the pins alone, on every computer in scope (#2136).
              <div
                className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto px-2.5 pt-0.5"
                data-session-list-scroll
              >
                {pinnedSection}
              </div>
            ) : isRemoteOrMulti && multi ? (
              <SessionListMultiComputerBody
                bulk={bulk}
                collapsedThreads={collapsedThreads}
                computersLayout={computersLayout}
                currentSessionId={currentSessionId}
                filtering={filtering}
                groupSelection={groupSelection}
                localLens={multi.localLens}
                onNewSession={onNewSession}
                onOpenComputerDetails={onOpenComputerDetails}
                onProjectFolderDialog={setProjectFolderDialog}
                onSelectSession={onSelectSession}
                onThreadBranchChange={onThreadBranchChange}
                pinnedSection={pinnedSection}
                projectFolderDialog={scopedRemoteSource ? projectFolderDialog : undefined}
                scope={multi.dataScope}
                scopedSource={scopedRemoteSource}
                search={activeSearch}
                sessionActions={sessionActions}
                sources={multi.computerSources.sources}
                subagentThreads={subagentThreads}
                testIdPrefix={testIdPrefix}
                view={view}
              />
            ) : (
              <SessionListSingleBody
                bulk={bulk}
                collapsedThreads={collapsedThreads}
                currentSessionId={currentSessionId}
                filtering={filtering}
                folders={folders}
                groupSelection={groupSelection}
                normalizedFilter={normalizedFilter}
                onNewSession={onNewSession}
                onProjectFolderDialog={setProjectFolderDialog}
                onSelectSession={onSelectSession}
                onThreadBranchChange={onThreadBranchChange}
                pinnedSection={pinnedSection}
                sessionActions={sessionActions}
                subagentThreads={subagentThreads}
                testIdPrefix={testIdPrefix}
                threads={threads}
                view={view}
              />
            )}
            <SessionListLocalDialogs
              folders={folders}
              projectFolderDialog={projectFolderDialog}
              projectLayout={projectLayout}
              scopedRemoteSource={scopedRemoteSource}
              setProjectFolderDialog={setProjectFolderDialog}
            />
            <SessionListTotals
              totals={effectiveTotals}
              uncountedNames={
                multiComputerVisible ? multi!.computerSources.uncountedNames : undefined
              }
              testIdPrefix={testIdPrefix}
            />
            {!isRemoteOrMulti ? <ArchivedCleanup view={view} testIdPrefix={testIdPrefix} /> : null}
            {bulk.folderMove ? (
              <SessionListSelectionFolders folders={bulk.folderMove} active={bulk.active} />
            ) : null}
          </div>
        </SessionListSubagentActionsHost>
      </SessionListLookContext>
    </SessionMenuOpenContext>
  );
}

function listComputerControls(multi: MultiComputerListState | null, view: SessionListViewModel) {
  const multiComputerVisible = multi?.multiComputerVisible === true;
  const scopedRemoteSource = multi?.scopedRemoteSource ?? null;
  const computersLayout = multi?.computersLayout ?? "separate";
  return {
    multiComputerVisible,
    scopedRemoteSource,
    computersLayout,
    isRemoteOrMulti: multiComputerVisible || scopedRemoteSource !== null,
    toolbarComputer:
      scopedRemoteSource?.key ?? (multi?.isScopedToLocal ? LOCAL_COMPUTER_ID : undefined),
    showAlwaysOnTop:
      !scopedRemoteSource && (!multiComputerVisible || computersLayout === "together"),
    computerLayoutOption:
      multiComputerVisible && view.setComputers
        ? { value: computersLayout, onValueChange: view.setComputers }
        : undefined,
  };
}

function openToolbarSession(
  open: SessionListProps["onNewSession"],
  computerId: ComputerSessionsSource["key"] | undefined
) {
  if (computerId) open({ computerId });
  else open();
}

/** Whether the list still waits on its first page, so an empty read is not yet an answer. */
function listLoading(view: SessionListViewModel): boolean {
  return view.groupBy === "none" ? view.catalog?.loading === true : view.groupsLoading;
}

function sessionListVisibleCount(
  view: SessionListViewModel,
  pinnedRead: SessionListViewModel["pinned"],
  threads: ReturnType<typeof buildSessionListThreads>,
  filter: string
): number | null {
  // The Pinned shelf counts pins, as its toggle does: a carried session lists under its pin.
  if (view.shelf === "pinned") return sessionListPinnedToggleCount(pinnedRead, false) ?? null;
  const pinned = pinnedRead?.sessions.length ?? 0;
  if (view.groupBy === "none") {
    return countThreadSessions(threads) - contextRowCount(view, threads) + pinned;
  }
  if (filter) return null;
  return view.groups.reduce((sum, group) => sum + group.total, pinned);
}

/** Context rows only hold the list's rows: the archive and a filtered list leave them uncounted. */
function contextRowCount(
  view: SessionListViewModel,
  threads: ReturnType<typeof buildSessionListThreads>
): number {
  if (view.shelf !== "archive" && !view.filtering) return 0;
  let count = 0;
  for (const thread of threads) {
    for (const row of [thread.session, ...thread.childSessions]) if (row.listContext) count += 1;
  }
  return count;
}
