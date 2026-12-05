import { Plus, SquareKanban } from "@compozy/ui/icons";
import { lazy, Suspense, type ReactNode } from "react";

import { Button, type TopbarSlotValue } from "@compozy/ui";

import {
  SESSION_BOARD_SORTS,
  SessionsBoard,
  SessionsBoardSelection,
  SessionFoldAllButton,
  SessionViewOptionsMenu,
  SessionWindowViewControls,
  sessionBoardSort,
} from "@/systems/session";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { useDataScope } from "@/systems/workspace";

import { OsSessionsDeriveHost } from "../../components/os-sessions-derive-host";
import { useOsAppLauncher } from "../../hooks/use-os-app-launcher";
import { useSessionBoardWindow } from "./hooks/use-session-board-window";
import { useSessionWindowRuntime } from "./hooks/use-session-window-runtime";
import { SessionBoardDrawer } from "./session-board-drawer";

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
 * the workspace / All projects scope and publishes its own head — "Sessions",
 * the view toggle, View options and "New session".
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
    board,
    lifecycle,
    actions,
    openForAgent,
    onOpen,
    openInDrawer,
    drawer,
  } = useSessionBoardWindow(windowId, sessionId, drawerOpen);

  const topbar: TopbarSlotValue = {
    glyph: <SquareKanban />,
    crumb: "Sessions",
    overflow: (
      <SessionWindowViewControls
        onManageComputers={() => launcher.openSettingsSection("computers")}
        onValueChange={setView}
        value={view.view}
        windowScopeId={windowId}
      />
    ),
    actions: (
      <>
        {board.lanes === null && (board.computerBands ?? null) === null ? null : (
          <SessionFoldAllButton
            allCollapsed={sidebar.foldAll === "collapsed"}
            onAllCollapsedChange={collapsed =>
              sidebar.setFoldAll(collapsed ? "collapsed" : "expanded")
            }
            testId="sessions-board"
          />
        )}
        <SessionViewOptionsMenu
          computerLayout={
            board.hasRemoteComputers && order.computerScope === "all"
              ? { value: order.computers, onValueChange: order.setComputers }
              : undefined
          }
          groupBy={board.groupBy}
          groupByOptions={board.groupByOptions}
          hideChildren={view.hideChildren}
          onGroupByChange={order.setGroupBy}
          onHideChildrenChange={view.setHideChildren}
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
          data-testid="sessions-board-new-session"
          onClick={() =>
            openForAgent(
              "",
              order.computerScope !== "all" ? { computerId: order.computerScope } : undefined
            )
          }
          size="sm"
          type="button"
          variant="secondary"
        >
          <Plus aria-hidden="true" data-icon="inline-start" />
          New session
        </Button>
      </>
    ),
  };

  const { deleteDialog, processDialog, renameDialog, laterDialog } = lifecycle;
  return (
    <OsSessionsDeriveHost workspaceId={scope?.kind === "project" ? scope.workspaceId : null}>
      {() => (
        <>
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
                <SessionsBoard
                  actions={actions}
                  board={board}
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
