import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { use } from "react";

import { useWorktreeScopeId } from "@/hooks/use-window-scope";

import { SessionWindowPhoneContext } from "../contexts/session-window-phone-context";
import { useSessionSidebarState } from "../hooks/use-session-sidebar-state";
import { useSessionWindowViewState } from "../hooks/use-session-window-view-state";
import type { SessionThreadBranchChange } from "../lib/session-thread-branch";
import type { SessionCreateOpenOptions } from "../lib/session-create-target";
import type { SessionListTarget, SessionPayload } from "../types";
import { SESSION_SIDEBAR_MIN_WIDTH } from "../lib/session-sidebar-width";
import { SessionWindowViewControls } from "./session-board/session-window-view-controls";
import { SessionList } from "./session-list/session-list";
import type { SessionListViewModel } from "../hooks/use-session-list-view";
import type { SessionLifecycleActionHandlers } from "../hooks/use-session-lifecycle-actions";

export interface SessionSidebarProps {
  open: boolean;
  sessions: readonly SessionPayload[];
  disconnected: boolean;
  collapsedThreadIds: readonly string[];
  subagentThreadIds: readonly string[];
  currentSessionId?: string;
  /** The session on screen; a subagent session is revealed under its parent row. */
  revealedSession?: SessionPayload | null;
  view: SessionListViewModel;
  onThreadBranchChange: SessionThreadBranchChange;
  onSelectSession: (session: SessionListTarget) => void;
  onManageComputers?: () => void;
  onNewSession: (options?: SessionCreateOpenOptions) => void;
  sessionActions: SessionLifecycleActionHandlers;
}

/**
 * In-window sessions rail: the same catalog body the dock's sessions surface
 * hosts, docked left of the transcript so the operator can switch sessions —
 * including spawned threads — without leaving the window. It fills its host:
 * `SessionSidebarLayout` owns the rail's width, resize and collapse. In a phone-width
 * window the rail heads its list with the window's view controls, which the head omits.
 */
export function SessionSidebar({
  open,
  sessions,
  disconnected,
  collapsedThreadIds,
  subagentThreadIds,
  currentSessionId,
  revealedSession,
  view,
  onThreadBranchChange,
  onSelectSession,
  onManageComputers,
  onNewSession,
  sessionActions,
}: SessionSidebarProps) {
  const locale = useLocale();

  const phone = use(SessionWindowPhoneContext);
  const { setOpen } = useSessionSidebarState();
  return (
    <aside
      aria-label={m.session_sidebar_sessions({}, { locale })}
      data-session-rail
      data-state={open ? "open" : "closed"}
      data-testid="session-sidebar"
      inert={!open}
      className="flex h-full w-full flex-col overflow-hidden bg-sunken"
    >
      {/* Rows lay out at the rail's floor while it animates closed, so they clip instead of reflowing. */}
      <div className="flex h-full w-full flex-col" style={{ minWidth: SESSION_SIDEBAR_MIN_WIDTH }}>
        {phone ? (
          <SessionSidebarViewControls
            onManageComputers={
              onManageComputers &&
              (() => {
                setOpen(false);
                onManageComputers();
              })
            }
          />
        ) : null}
        <div className="flex min-h-0 w-full flex-1 flex-col pt-1.5">
          <SessionList
            view={view}
            sessions={sessions}
            disconnected={disconnected}
            collapsedThreadIds={collapsedThreadIds}
            subagentThreadIds={subagentThreadIds}
            currentSessionId={currentSessionId}
            revealedSession={revealedSession}
            onThreadBranchChange={onThreadBranchChange}
            onSelectSession={target => {
              if (phone) setOpen(false);
              onSelectSession(target);
            }}
            onNewSession={(...args) => {
              if (phone) setOpen(false);
              onNewSession(...args);
            }}
            sessionActions={sessionActions}
            testIdPrefix="session-sidebar"
          />
        </div>
      </div>
    </aside>
  );
}

/** List | Kanban and the computer scope at the top of the rail, for this window. */
function SessionSidebarViewControls({
  onManageComputers,
}: Pick<SessionSidebarProps, "onManageComputers">) {
  const windowScopeId = useWorktreeScopeId();
  const view = useSessionWindowViewState();
  return (
    <div
      className="flex shrink-0 border-b border-line px-3 py-2 [&>div]:flex-wrap"
      data-testid="session-sidebar-view-controls"
    >
      <SessionWindowViewControls
        onManageComputers={onManageComputers}
        onValueChange={view.setView}
        value={view.view}
        windowScopeId={windowScopeId}
      />
    </div>
  );
}
