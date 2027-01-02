import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { hasMultipleLabelSections } from "../../lib/session-list-label-occurrence";
import { useSelector } from "@xstate/store-react";
import { type ReactNode } from "react";

import { useWorktreeScopeId } from "@/hooks/use-window-scope";
import { useComputers } from "@/systems/computers";

import { SessionListExcludedRowKeysContext } from "../../contexts/session-list-excluded-row-keys-context";
import { SessionLabelGroupsContext } from "../../contexts/session-label-groups-context-value";
import { SessionListMessageStatusContext } from "../../contexts/session-list-message-status-context-value";
import { SessionMenuOpenContext } from "../../contexts/session-menu-open-context-value";
import { sourceCatalogKey } from "../../lib/session-labels-model";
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
import { getSessionListNewFolderMultiComputerNote } from "../../lib/session-list-view-helpers";
import { SessionListLookContext } from "../../lib/session-list-look";
import { onSessionListResultKey } from "../../lib/session-list-result-keys";
import { sessionListSearchesShelf } from "../../lib/session-list-shelf";
import { sessionThreadFolds } from "../../lib/session-sidebar-scope";
import type { SessionThreadBranchChange } from "../../lib/session-thread-branch";
import type { SessionListTarget, SessionPayload } from "../../types";
import { SessionListLocalDialogs } from "./session-list-local-dialogs";
import { SessionListControls } from "./session-list-controls";
import { SessionListModelProvider } from "./session-list-model-provider";
import { SessionListFilterChipsRow } from "./session-list-filter";
import { SessionListFooter, SessionListMain } from "./session-list-main";
import { filterMatchesNothing, listComputerCounts } from "./session-list-computer-counts";
import { SessionListMissingMains } from "./session-list-missing-mains";
import { SessionListSearchNotes, SessionListSearchTail } from "./session-list-messages";
import { SessionListAlwaysOnOlderComputers } from "./session-list-always-on-older-computers";
import { SessionListPriorityTabs } from "./session-list-needs-you";
import { SessionListSearchAll, SessionListSearchField } from "./session-list-search";
import { SessionListShownRowsProvider } from "./session-list-shown-rows-provider";
import {
  SessionListOfflineNotice,
  SessionListScopeRemovedNotice,
} from "./session-list-scope-notice";
import { SessionListStatus } from "./session-list-status";
import { SessionListSubagentActionsHost } from "./session-list-subagent-actions";
import {
  listComputerControls,
  openToolbarSession,
  sessionListHeaderCount,
} from "./session-list-core-helpers";
import { useSessionListTopShelf } from "../../hooks/use-session-list-top-shelf";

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

function resolveToolbarNewFolder(
  input: {
    multiComputerVisible: boolean;
    scopedRemoteSource: ComputerSessionsSource | null;
    view: SessionListViewModel;
    hasSessionLayout: boolean;
    hasProjectLayout: boolean;
    openSessionFolder: () => void;
    openProjectFolder: () => void;
  },
  locale: Locale
): { onNewFolder?: () => void; newFolderUnavailable: string | null } {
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
      newFolderUnavailable: getSessionListNewFolderMultiComputerNote({}, { locale }),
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
        ? m.session_sidebar_group_by_project_to_add_folders({}, { locale })
        : m.session_sidebar_folders_arent_available_on_this_computer_right_now({}, { locale }),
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
  return (
    <SessionListModelProvider>
      <SessionListShownRowsProvider>
        {needsComputers ? (
          <SessionListWithComputers {...props} />
        ) : (
          <SessionListCore {...props} multi={null} />
        )}
      </SessionListShownRowsProvider>
    </SessionListModelProvider>
  );
}

function SessionListWithComputers(props: SessionListProps) {
  const multi = useSessionListComputers(props.view);
  const view = multi.computerSources.hasRemoteComputers
    ? { ...props.view, labelSources: multi.multiLabelSources }
    : props.view;
  return <SessionListCore {...props} view={view} multi={multi} />;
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
  const locale = useLocale();

  const { contentRef, sessionActions, announcement } = useSessionListContent(
    hostActions,
    testIdPrefix,
    currentSessionId
  );
  const {
    activeSearch,
    listed,
    messages,
    normalizedFilter,
    projectFolderDialog,
    searchInputRef,
    setProjectFolderDialog,
    setSearch,
    threads,
  } = useSessionListSearch(view, sessions, revealedSession, multi);
  const projectLayout = view.projectFolders?.layout;
  const grouped = view.groupBy !== "none";
  // The read the Pinned rows, the toolbar count and the header count all share: every computer's
  // pins where several are in view, else the list's own.
  const pinnedRead = multi?.multiComputerPinned ?? view.pinned;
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
    computerLayoutOption,
  } = listComputerControls(multi, view);
  const visibleCount = sessionListHeaderCount(view, pinnedRead, threads, normalizedFilter, {
    multi,
    scoped: scopedRemoteSource,
  });

  const { alwaysOnAgents, topTab, setTopTab, prioritySessions, needsYouRead, excludedBodyRowKeys } =
    useSessionListTopShelf(view, multi, pinnedRead);
  const facetsMatchNothing = filterMatchesNothing(view, pinnedRead, multi, scopedRemoteSource);
  const searchTail = (
    <SessionListSearchTail onSelectSession={onSelectSession} search={messages}>
      {sessionListSearchesShelf(view.shelf, activeSearch) ? (
        <SessionListSearchAll inputRef={searchInputRef} setShelf={view.setShelf} />
      ) : null}
    </SessionListSearchTail>
  );
  const folders = useSessionListFolderLayout(view, threads, filtering);
  const { layout } = folders;
  const { bulk, groupSelection, subagentActions } = useSessionListSelection({
    prioritySessions,
    selectionKey: view.selectionKey,
    shelf: view.shelf,
    grouped: grouped || isRemoteOrMulti,
    labelGrouped: hasMultipleLabelSections(view),
    sessions: listed,
    visibleThreads: folders.visibleThreads,
    collapsedThreads,
    layout,
    sessionActions,
  });

  // BR-9: only the active list has the Needs you / Pinned tabs over its body; the Always-on shelf
  // notes there the computers it cannot read (US-002 EC-2).
  const pinnedSection =
    view.shelf === "active" ? (
      <SessionListPriorityTabs
        activeTab={topTab}
        selection={view.readOnly ? undefined : bulk.rowSelection}
        collapsedThreads={collapsedThreads}
        currentSessionId={currentSessionId}
        filtering={filtering}
        needsYou={needsYouRead}
        onSelectSession={onSelectSession}
        onSelectTab={setTopTab}
        onThreadBranchChange={onThreadBranchChange}
        pinnedOverride={multi?.multiComputerPinned}
        sessionActions={sessionActions}
        subagentThreads={subagentThreads}
        testIdPrefix={testIdPrefix}
        view={view}
      />
    ) : (
      <SessionListAlwaysOnOlderComputers
        computers={multi?.alwaysOnOmitted}
        shelf={view.shelf}
        testIdPrefix={testIdPrefix}
      />
    );
  const toolbarNewSession = () => openToolbarSession(onNewSession, toolbarComputer);

  const toolbarNewFolder = resolveToolbarNewFolder(
    {
      multiComputerVisible,
      scopedRemoteSource,
      view,
      hasSessionLayout: layout !== undefined,
      hasProjectLayout: projectLayout !== undefined,
      openSessionFolder: () => folders.setDialog({ kind: "create" }),
      openProjectFolder: () => setProjectFolderDialog({ kind: "create" }),
    },
    locale
  );

  const { effectiveLaterCount } = listComputerCounts(view, multi, scopedRemoteSource);
  const labelGroupsLookup = (
    computerId: Parameters<typeof sourceCatalogKey>[0],
    profileId: string
  ) => view.labelSources?.bySourceKey.get(sourceCatalogKey(computerId, profileId))?.groups ?? [];

  return (
    <SessionLabelGroupsContext value={labelGroupsLookup}>
      <SessionMenuOpenContext value={onSelectSession}>
        <SessionListLookContext
          value={{
            archive: view.shelf === "archive",
            later: view.shelf === "later",
            filtering: view.filtering,
          }}
        >
          <SessionListSubagentActionsHost actions={subagentActions}>
            <div
              className="@container/sessions flex min-h-0 flex-1 flex-col"
              data-testid={`${testIdPrefix}-content`}
              onKeyDown={event => {
                onSessionListResultKey(event, {
                  searching: filtering,
                  selecting: bulk.active,
                  field: searchInputRef.current,
                  clear: () => setSearch(""),
                });
                bulk.onKeyDown(event);
              }}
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
                pinnedCount={
                  view.shelf === "always_on"
                    ? undefined
                    : sessionListPinnedToggleCount(pinnedRead, filtering, locale)
                }
                alwaysOnAgents={alwaysOnAgents}
                view={view}
                onNewSession={toolbarNewSession}
                {...toolbarNewFolder}
                testIdPrefix={testIdPrefix}
              />
              <SessionListSearchField
                contentRef={contentRef}
                inputRef={searchInputRef}
                onChange={setSearch}
                value={activeSearch}
                view={view}
              />
              <SessionListSearchNotes search={messages} />
              <SessionListFilterChipsRow testIdPrefix={testIdPrefix} view={view} />
              {scopeNotice ?? resolveScopeNotice(multi, testIdPrefix)}
              <SessionListMissingMains
                allProjects={view.allProjects}
                computerId={scopedRemoteSource?.key ?? view.computerId}
                enabled={view.shelf === "active"}
                heldOnly={multiComputerVisible}
                focusedWorkspaceId={view.focusedWorkspaceId}
                onSelectSession={onSelectSession}
                readOnly={view.readOnly || scopedRemoteSource?.canOperate === false}
              />
              <SessionListStatus disconnected={disconnected} view={view} />
              <SessionListExcludedRowKeysContext value={excludedBodyRowKeys}>
                <SessionListMessageStatusContext value={messages.status}>
                  <SessionListMain
                    body={{
                      bulk,
                      collapsedThreads,
                      currentSessionId,
                      filtering,
                      folders,
                      groupSelection,
                      normalizedFilter,
                      onNewSession,
                      onProjectFolderDialog: setProjectFolderDialog,
                      onSelectSession,
                      onThreadBranchChange,
                      pinnedSection,
                      searchAll: searchTail,
                      sessionActions,
                      subagentThreads,
                      testIdPrefix,
                      threads,
                      view,
                    }}
                    computers={{ isRemoteOrMulti, scopedRemoteSource, computersLayout }}
                    filterMatchesNothing={facetsMatchNothing}
                    multi={multi}
                    onOpenComputerDetails={onOpenComputerDetails}
                    projectFolderDialog={projectFolderDialog}
                    search={activeSearch}
                  />
                </SessionListMessageStatusContext>
              </SessionListExcludedRowKeysContext>
              <SessionListLocalDialogs
                folders={folders}
                projectFolderDialog={projectFolderDialog}
                projectLayout={projectLayout}
                scopedRemoteSource={scopedRemoteSource}
                setProjectFolderDialog={setProjectFolderDialog}
              />
              <SessionListFooter
                bulk={bulk}
                multi={multi}
                scopedRemoteSource={scopedRemoteSource}
                testIdPrefix={testIdPrefix}
                view={view}
              />
            </div>
          </SessionListSubagentActionsHost>
        </SessionListLookContext>
      </SessionMenuOpenContext>
    </SessionLabelGroupsContext>
  );
}
