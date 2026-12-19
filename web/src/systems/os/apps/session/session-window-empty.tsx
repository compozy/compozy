import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { lazy, Suspense, use, type ReactNode } from "react";
import { MessagesSquare, Plus } from "@compozy/ui/icons";

import { Button, Empty } from "@compozy/ui";
import { useDataScope } from "@/systems/workspace";

import { useEmptySessionPane } from "./hooks/use-empty-session-pane";
import { OsSessionsDeriveHost } from "../../components/os-sessions-derive-host";
import { SessionDeriveContext, SessionSidebar, SessionSidebarLayout } from "@/systems/session";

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
  return (
    <SessionWindowEmptyHost>
      <EmptySessionPane windowId={windowId} />
    </SessionWindowEmptyHost>
  );
}

function EmptySessionPane({ windowId }: { windowId: string }) {
  const locale = useLocale();
  const { setBody, sidebar, manageComputers } = useEmptySessionPane(windowId);
  return (
    <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden" ref={setBody}>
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
            onManageComputers={manageComputers}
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
                {m.shell_apps_new_session({}, { locale })}
              </Button>
            }
            description={m.shell_apps_pick_one_from_the_list_or_start_a({}, { locale })}
            icon={MessagesSquare}
            title={m.shell_apps_no_session_selected({}, { locale })}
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
  );
}
