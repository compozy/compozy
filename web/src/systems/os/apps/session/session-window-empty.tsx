import { lazy, Suspense, use, type ReactNode } from "react";
import { MessagesSquare, Plus } from "@compozy/ui/icons";

import { Button, Empty, useTopbarSlot } from "@compozy/ui";
import { useDataScope } from "@/systems/workspace";

import { OsSessionsDeriveHost } from "../../components/os-sessions-derive-host";
import { useOsAppLauncher } from "../../hooks/use-os-app-launcher";
import { useSessionWindowSidebar } from "./use-session-window-sidebar";
import {
  SessionDeriveContext,
  SessionPanelToggle,
  SessionSidebar,
  SessionSidebarLayout,
  SessionWindowViewControls,
  useSessionWindowViewState,
} from "@/systems/session";

const SessionProcessChoiceDialog = lazy(() =>
  import("@/systems/session").then(module => ({
    default: module.SessionProcessChoiceDialog,
  }))
);
const SessionLaterDialog = lazy(() =>
  import("@/systems/session").then(module => ({
    default: module.SessionLaterDialog,
  }))
);
const SessionRenameDialog = lazy(() =>
  import("@/systems/session").then(module => ({
    default: module.SessionRenameDialog,
  }))
);

function SessionWindowEmptyHost({ children }: { children: ReactNode }) {
  const scope = useDataScope();
  if (use(SessionDeriveContext) !== null) return children;
  return (
    <OsSessionsDeriveHost workspaceId={scope?.kind === "project" ? scope.workspaceId : null}>
      {() => children}
    </OsSessionsDeriveHost>
  );
}

/** Keep catalog actions and their confirmation dialogs available without an active session. */
export function SessionWindowEmpty({ windowId }: { windowId: string }) {
  const launcher = useOsAppLauncher();
  const sidebar = useSessionWindowSidebar({ windowId });
  const view = useSessionWindowViewState();

  useTopbarSlot({
    crumb: <span className="text-muted-foreground">Sessions</span>,
    overflow: (
      <SessionWindowViewControls
        onManageComputers={() => launcher.openSettingsSection("computers")}
        onValueChange={view.setView}
        value={view.view}
        windowScopeId={windowId}
      />
    ),
    start: <SessionPanelToggle panel="sidebar" open={sidebar.open} onToggle={sidebar.toggle} />,
  });

  return (
    <SessionWindowEmptyHost>
      <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden">
        <SessionSidebarLayout
          sidebar={
            <SessionSidebar
              open={sidebar.open}
              sessions={sidebar.sessions}
              disconnected={sidebar.disconnected}
              collapsedThreadIds={sidebar.collapsedThreadIds}
              subagentThreadIds={sidebar.subagentThreadIds}
              view={sidebar.view}
              onThreadBranchChange={sidebar.onThreadBranchChange}
              onSelectSession={sidebar.onSelectSession}
              onNewSession={sidebar.onNewSession}
              sessionActions={sidebar.sessionActions}
            />
          }
        >
          <div
            className="flex min-h-0 min-w-0 flex-1 items-center justify-center"
            data-testid="session-window-empty"
          >
            <Empty
              action={
                <Button
                  data-testid="session-window-empty-new"
                  onClick={() => sidebar.onNewSession()}
                  type="button"
                  variant="primary"
                >
                  <Plus aria-hidden="true" data-icon="inline-start" />
                  New session
                </Button>
              }
              description="Pick one from the list, or start a new one."
              icon={MessagesSquare}
              title="No session selected"
            />
          </div>
        </SessionSidebarLayout>
        {sidebar.rowProcessDialog.open ? (
          <Suspense fallback={null}>
            <SessionProcessChoiceDialog {...sidebar.rowProcessDialog} />
          </Suspense>
        ) : null}
        {sidebar.rowLaterDialog.open ? (
          <Suspense fallback={null}>
            <SessionLaterDialog {...sidebar.rowLaterDialog} />
          </Suspense>
        ) : null}
        {sidebar.rowRenameDialog.open && sidebar.rowRenameDialog.session ? (
          <Suspense fallback={null}>
            <SessionRenameDialog
              open
              onOpenChange={sidebar.rowRenameDialog.onOpenChange}
              session={sidebar.rowRenameDialog.session}
              isRenaming={sidebar.rowRenameDialog.isRenaming}
              onConfirm={sidebar.rowRenameDialog.onConfirm}
            />
          </Suspense>
        ) : null}
      </div>
    </SessionWindowEmptyHost>
  );
}
