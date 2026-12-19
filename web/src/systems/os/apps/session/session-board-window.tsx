import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { Plus } from "@compozy/ui/icons";
import { lazy, Suspense, type ReactNode } from "react";

import { Button, type TopbarSlotValue } from "@compozy/ui";

import {
  DEFAULT_SESSION_LIST_FILTERS,
  SESSION_BOARD_SORTS,
  SessionsBoard,
  SessionsBoardSelection,
  SessionFoldAllButton,
  SessionListFilterButton,
  SessionListFilterChips,
  SessionViewOptionsMenu,
  SessionWindowViewControls,
  sessionBoardSort,
} from "@/systems/session";
import { SessionListModelProvider } from "@/systems/session/components/session-list/session-list-model-provider";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { useDataScope } from "@/systems/workspace";

import { OsSessionsDeriveHost } from "../../components/os-sessions-derive-host";
import { useOsAppLauncher } from "../../hooks/use-os-app-launcher";
import { useSessionBoardWindow } from "./hooks/use-session-board-window";
import { useSessionWindowRuntime } from "./hooks/use-session-window-runtime";
import { SessionBoardDrawer } from "./session-board-drawer";
import { useSessionWindowSize } from "./hooks/use-session-window-size";

const SessionProcessChoiceDialog = lazy(() =>
  import("@/systems/session").then(module => ({
    default: module.SessionProcessChoiceDialog,
  }))
);
const SessionDeleteDialog = lazy(() =>
  import("@/systems/session/components/session-delete-dialog").then(module => ({
    default: module.SessionDeleteDialog,
  }))
);
const SessionLaterDialog = lazy(() =>
  import("@/systems/session/components/session-later-dialog").then(module => ({
    default: module.SessionLaterDialog,
  }))
);
const SessionRenameDialog = lazy(() =>
  import("@/systems/session/components/session-rename-dialog").then(module => ({
    default: module.SessionRenameDialog,
  }))
);

/**
 * The session window in Kanban mode (US-011): the body becomes the board for
 * the workspace / All projects scope and publishes its own head — the view controls
 * at its start edge ("Session view" menu in a phone-width window), "Sessions",
 * View options and "New session".
 * A card opens its session in the drawer beside the board (#1052): the window keeps
 * that session as its own, so List, a reload and a restore all show the same one. Its
 * context menu and `…` run the same verbs as a session list row. Cards select like list
 * rows (#1053): selection gestures never open the drawer, and the selection bar takes the
 * head's actions while any are selected.
 */
export function SessionBoardWindow({
  windowId,
  session,
}: {
  windowId: string;
  /** The window's session view, shown in the drawer while the route asks for it. */
  session: ReactNode;
}) {
  const locale = useLocale();
  const scope = useDataScope();
  const launcher = useOsAppLauncher();
  const runtime = useSessionWindowRuntime(windowId);
  const { sessionId } = runtime;
  const drawerOpen = runtime.drawerOpen && sessionId !== null;
  const {
    view,
    setView,
    order,
    sidebar,
    profile,
    labelState,
    labelSources,
    board,
    lifecycle,
    actions,
    openForAgent,
    onOpen,
    openInDrawer,
    drawer,
  } = useSessionBoardWindow(windowId, sessionId, drawerOpen);
  const { setBody, phone, width } = useSessionWindowSize();
  // Leave room for the board actions and both split-window controls.
  const iconOnly = width !== null && width < 560;

  const labelColumnsActive = labelState.view.columnGroup !== null;
  const labelSwimlanesActive = !labelColumnsActive && labelState.view.groupBy !== null;
  const boardLabelFilter = !labelSources.allUnsupported
    ? {
        view: labelState.view,
        facets: labelSources.facets,
        multiSource: labelSources.sources.length > 1,
        allUnsupported: labelSources.allUnsupported,
        onChange: labelState.setView,
        onClear: labelState.clearFilters,
      }
    : null;
  const labelViewOptions = !labelSources.allUnsupported
    ? {
        facets: labelSources.facets,
        sortGroup: labelState.view.sortGroup,
        onSortGroupChange: (sortGroup: typeof labelState.view.sortGroup) =>
          labelState.updateView(current => ({ ...current, sortGroup })),
        groupByGroup: labelState.view.groupBy,
        onGroupByGroupChange: (groupBy: typeof labelState.view.groupBy) => {
          labelState.updateView(current => ({ ...current, groupBy }));
          if (groupBy !== null && order.groupBy !== "none") {
            order.setGroupBy("none");
          }
        },
        columnGroup: labelState.view.columnGroup,
        onColumnGroupChange: (columnGroup: typeof labelState.view.columnGroup) =>
          labelState.updateView(current => ({ ...current, columnGroup })),
      }
    : undefined;

  const topbar: TopbarSlotValue = {
    start: (
      <SessionWindowViewControls
        compact={iconOnly ? "icon" : phone}
        onManageComputers={() => launcher.openSettingsSection("computers")}
        onValueChange={setView}
        value={view.view}
        windowScopeId={windowId}
      />
    ),
    crumb: m.shell_apps_sessions({}, { locale }),
    actions: (
      <>
        {labelBoardButtonOrFold(board, sidebar, labelColumnsActive, labelSwimlanesActive)}
        {boardLabelFilter ? (
          <SessionListModelProvider>
            <SessionListFilterButton
              agents={[]}
              filters={DEFAULT_SESSION_LIST_FILTERS}
              labels={boardLabelFilter}
              onChange={() => undefined}
              projects={null}
              testIdPrefix="sessions-board"
            />
          </SessionListModelProvider>
        ) : null}
        <SessionViewOptionsMenu
          computerLayout={
            board.hasRemoteComputers && order.computerScope === "all"
              ? { value: order.computers, onValueChange: order.setComputers }
              : undefined
          }
          groupBy={labelSwimlanesActive ? "none" : board.groupBy}
          groupByOptions={board.groupByOptions}
          hideChildren={view.hideChildren}
          labelOptions={labelViewOptions}
          onGroupByChange={next => {
            if (labelState.view.groupBy !== null) {
              labelState.updateView(current => ({ ...current, groupBy: null }));
            }
            order.setGroupBy(next);
          }}
          onHideChildrenChange={labelColumnsActive ? undefined : view.setHideChildren}
          onShowAutomationChange={sidebar.setShowAutomation}
          onShowEmptyProjectsChange={sidebar.setShowEmptyProjects}
          onSortChange={order.setSort}
          showAutomation={sidebar.showAutomation}
          showEmptyProjects={sidebar.showEmptyProjects}
          sort={sessionBoardSort(order.sort)}
          sortOptions={SESSION_BOARD_SORTS}
          testId="sessions-board"
        />
        <Button
          aria-label={m.shell_apps_new_session({}, { locale })}
          data-testid="sessions-board-new-session"
          onClick={() =>
            openForAgent(
              "",
              order.computerScope !== "all" ? { computerId: order.computerScope } : undefined
            )
          }
          size={phone ? "icon-sm" : "sm"}
          type="button"
          variant="secondary"
        >
          <Plus aria-hidden="true" data-icon="inline-start" />
          {!phone && m.shell_apps_new_session({}, { locale })}
        </Button>
      </>
    ),
  };

  const { deleteDialog, processDialog, renameDialog, laterDialog } = lifecycle;
  return (
    <OsSessionsDeriveHost workspaceId={scope?.kind === "project" ? scope.workspaceId : null}>
      {() => (
        <>
          <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden" ref={setBody}>
            <SessionBoardDrawer
              actions={actions}
              computerId={runtime.computerId}
              onClose={drawer.close}
              onExpand={() => setView("list")}
              onOpenSession={openInDrawer}
              onStep={drawer.step}
              onWidthChange={view.setDrawerWidth}
              open={drawerOpen}
              returnFocus={drawer.returnFocus}
              session={session}
              sessionId={sessionId}
              width={view.drawerWidth}
            >
              <SessionsBoardSelection
                paused={board.lanesLoading || board.lanesError !== undefined}
                selectionKey={board.selectionKey}
                sessionActions={actions}
                topbar={topbar}
              >
                <div
                  className="flex min-h-0 min-w-0 flex-1 flex-col"
                  ref={drawer.boardRef}
                  {...drawer.boardPointerHandlers}
                >
                  {boardLabelFilter && labelState.hasFilters ? (
                    <div className="pt-2">
                      <SessionListModelProvider>
                        <SessionListFilterChips
                          agents={[]}
                          filters={DEFAULT_SESSION_LIST_FILTERS}
                          labels={boardLabelFilter}
                          onChange={() => undefined}
                          projects={null}
                          testIdPrefix="sessions-board"
                        />
                      </SessionListModelProvider>
                    </div>
                  ) : null}
                  <SessionsBoard
                    actions={actions}
                    board={board}
                    labelBoard={{
                      scope,
                      lens: profile.params,
                      labelView: labelState.view,
                      labelSources,
                      onLabelViewChange: labelState.setView,
                      onToggleFold: labelState.toggleFold,
                    }}
                    currentSessionId={
                      sessionId === null
                        ? null
                        : sessionRowKeyFor({ id: sessionId, computerId: runtime.computerId })
                    }
                    onOpen={onOpen}
                  />
                </div>
              </SessionsBoardSelection>
            </SessionBoardDrawer>
          </div>
          {deleteDialog.session ? (
            <Suspense fallback={null}>
              <SessionDeleteDialog
                isDeleting={deleteDialog.isDeleting}
                processCount={deleteDialog.processCount}
                childSessions={deleteDialog.childSessions}
                sideChats={deleteDialog.sideChats}
                onConfirm={deleteDialog.onConfirm}
                onOpenChange={deleteDialog.onOpenChange}
                onRetry={deleteDialog.onRetry}
                open={deleteDialog.open}
                results={deleteDialog.results}
                session={deleteDialog.session}
                sessions={deleteDialog.sessions}
                subagents={deleteDialog.subagents}
              />
            </Suspense>
          ) : null}
          {processDialog.open ? (
            <Suspense fallback={null}>
              <SessionProcessChoiceDialog {...processDialog} />
            </Suspense>
          ) : null}
          {laterDialog.open ? (
            <Suspense fallback={null}>
              <SessionLaterDialog {...laterDialog} />
            </Suspense>
          ) : null}
          {renameDialog.open && renameDialog.session ? (
            <Suspense fallback={null}>
              <SessionRenameDialog
                isRenaming={renameDialog.isRenaming}
                onConfirm={renameDialog.onConfirm}
                onOpenChange={renameDialog.onOpenChange}
                open
                session={renameDialog.session}
              />
            </Suspense>
          ) : null}
        </>
      )}
    </OsSessionsDeriveHost>
  );
}

function labelBoardButtonOrFold(
  board: ReturnType<typeof useSessionBoardWindow>["board"],
  sidebar: ReturnType<typeof useSessionBoardWindow>["sidebar"],
  labelColumnsActive: boolean,
  labelSwimlanesActive: boolean
) {
  if (labelColumnsActive) return null;
  if (board.lanes === null && (board.computerBands ?? null) === null && !labelSwimlanesActive) {
    return null;
  }
  return (
    <SessionFoldAllButton
      allCollapsed={sidebar.foldAll === "collapsed"}
      onAllCollapsedChange={collapsed => sidebar.setFoldAll(collapsed ? "collapsed" : "expanded")}
      testId="sessions-board"
    />
  );
}
