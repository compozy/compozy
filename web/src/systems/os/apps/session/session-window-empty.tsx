import { lazy, Suspense, use, useState, type ReactNode } from "react";
import { MessagesSquare, Plus } from "@compozy/ui/icons";

import { Button, Empty, useTopbarSlot } from "@compozy/ui";
import { useDataScope } from "@/systems/workspace";

import { OsSessionsDeriveHost } from "../../components/os-sessions-derive-host";
import { useOsAppLauncher } from "../../hooks/use-os-app-launcher";
import { useMeasuredWidth } from "./use-measured-width";
import { useSessionWindowSidebar } from "./use-session-window-sidebar";
import {
  SessionDeriveContext,
  SessionPanelToggle,
  SessionSidebar,
  SessionSidebarLayout,
  SessionWindowViewControls,
  isSessionWindowPhone,
  useSessionSidebarState,
  useSessionWindowViewState,
  type SessionWindowViewMode,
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

/**
 * The head's start edge over the list view: the rail toggle and the view controls. With the
 * rail open the edge spans the rail, so its divider continues the rail's own; with the rail
 * closed the controls fold into one menu. A phone-width window keeps them in the rail.
 */
function SessionListHeadStart({
  windowId,
  phone,
  rail,
  view,
  onViewChange,
  onManageComputers,
}: {
  windowId: string;
  phone: boolean;
  /** The window's rail; the head renders outside the window, so it comes in resolved. */
  rail: { open: boolean; toggle: () => void; width: number };
  view: SessionWindowViewMode;
  onViewChange: (next: SessionWindowViewMode) => void;
  onManageComputers: () => void;
}) {
  const { open, toggle, width } = rail;
  const aligned = open && !phone;
  return (
    <div
      className={
        aligned
          ? "flex h-window-head items-center gap-2 border-r border-line pr-3"
          : "flex items-center gap-1"
      }
      data-testid="session-window-head-start"
      style={aligned ? { width: `calc(${width}px - 1rem)` } : undefined}
    >
      <SessionPanelToggle panel="sidebar" open={open} onToggle={toggle} />
      {phone ? null : (
        <SessionWindowViewControls
          compact={!aligned}
          onManageComputers={onManageComputers}
          onValueChange={onViewChange}
          value={view}
          windowScopeId={windowId}
        />
      )}
    </div>
  );
}

/** Keep catalog actions and their confirmation dialogs available without an active session. */
export function SessionWindowEmpty({ windowId }: { windowId: string }) {
  const launcher = useOsAppLauncher();
  const sidebar = useSessionWindowSidebar({ windowId });
  const view = useSessionWindowViewState();
  const { width: savedRailWidth } = useSessionSidebarState();
  const [body, setBody] = useState<HTMLDivElement | null>(null);
  const bodyWidth = useMeasuredWidth(body);
  const phone = isSessionWindowPhone(bodyWidth);
  // The rail never takes more than half the window, so neither does the head's divider.
  const railWidth = bodyWidth === null ? savedRailWidth : Math.min(savedRailWidth, bodyWidth / 2);

  useTopbarSlot({
    crumb: <span className="text-muted-foreground">Sessions</span>,
    start: (
      <SessionListHeadStart
        onManageComputers={() => launcher.openSettingsSection("computers")}
        onViewChange={view.setView}
        phone={phone}
        rail={{ open: sidebar.open, toggle: sidebar.toggle, width: railWidth }}
        view={view.view}
        windowId={windowId}
      />
    ),
  });

  return (
    <SessionWindowEmptyHost>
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
