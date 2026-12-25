import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { use, type ReactNode } from "react";
import { MessagesSquare, Plus } from "@compozy/ui/icons";

import { Button, Empty } from "@compozy/ui";
import { useDataScope } from "@/systems/workspace";

import { useEmptySessionPane } from "./hooks/use-empty-session-pane";
import { OsSessionsDeriveHost } from "../../components/os-sessions-derive-host";
import { SessionDeriveContext, SessionSidebar, SessionSidebarLayout } from "@/systems/session";
import { SessionWindowRowDialogs } from "./session-window-row-dialogs";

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
  const { setBody, sidebar, manageComputers, phone, showSessions } = useEmptySessionPane(windowId);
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
              <div className="flex flex-wrap items-center justify-center gap-2">
                {phone || !sidebar.open ? (
                  <Button onClick={showSessions} variant="secondary" type="button">
                    {m.shell_apps_show_sessions({}, { locale })}
                  </Button>
                ) : null}
                <Button
                  data-testid="session-window-empty-new"
                  onClick={() => sidebar.onNewSession()}
                  type="button"
                  variant="primary"
                >
                  <Plus aria-hidden="true" data-icon="inline-start" />
                  {m.shell_apps_new_session({}, { locale })}
                </Button>
              </div>
            }
            description={
              !phone && sidebar.open
                ? m.shell_apps_pick_one_from_the_list_or_start_a({}, { locale })
                : undefined
            }
            icon={MessagesSquare}
            title={m.shell_apps_no_session_selected({}, { locale })}
          />
        </div>
      </SessionSidebarLayout>
      <SessionWindowRowDialogs sidebar={sidebar} />
    </div>
  );
}
