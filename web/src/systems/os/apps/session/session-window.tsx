import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { DeferredSessionLaterDialog, useSessionWindowViewState } from "@/systems/session";

import { useSessionWindowController } from "./hooks/use-session-window-controller";
import { useSessionFindRoute } from "./hooks/use-session-find-route";
import { SessionBoardWindow } from "./session-board-window";
import { SessionMapWindow } from "./session-map-window";
import { preloadSessionWindowModules } from "./session-window-module-loader";
import { SessionProfileOwnerNotice } from "./session-profile-owner-notice";
import { SessionWindowEmpty } from "./session-window-empty";
import { SessionWindowNotice, SessionWindowView } from "./session-window-view";

// This controller is itself route-local and lazy. Once it is requested, warm
// the chat surface chunks together so nested lazy boundaries do not waterfall. The Later
// dialog follows them, so its first open is immediate.
void preloadSessionWindowModules()
  .then(() => DeferredSessionLaterDialog.load())
  .catch(() => undefined);

/**
 * Session window controller: parses `agent + session` identity from the window's
 * WM location, then resolves the session under the active profile before
 * rehosting the session view.
 *
 * The primary read is the profile-enforced by-id route rather than the
 * workspace one, because only the former compares the session's owner against
 * the scope. Its 404 is what makes a foreign session distinguishable from a
 * deleted one — and until the aggregate lookup answers, this window commits to
 * neither: closing it while that request is in flight is what made a perfectly
 * visible session look deleted.
 */

export function SessionWindow({ windowId }: { windowId: string }) {
  const { view } = useSessionWindowViewState();
  // On Kanban the board owns the window body; it shows the window's session in its drawer
  // (#1052) through `SessionWindowSession`, so the session resolves only while it is shown.
  if (view === "kanban") {
    return (
      <SessionBoardWindow
        windowId={windowId}
        session={<SessionWindowSession windowId={windowId} />}
      />
    );
  }
  // The map shows the window's session in the same drawer.
  if (view === "map") {
    return (
      <SessionMapWindow
        windowId={windowId}
        session={<SessionWindowSession windowId={windowId} />}
      />
    );
  }
  return <SessionWindowSession windowId={windowId} />;
}

/**
 * The window's session at full size, or inside the board drawer: the one session view both
 * hosts mount, resolution and notices included.
 */
export function SessionWindowSession({ windowId }: { windowId: string }) {
  const locale = useLocale();
  const {
    agentName,
    computerId,
    crossesWorkspace,
    deletedLocally,
    effectiveLiveTailEnabled,
    error,
    foreign,
    isLoading,
    isFetching,
    focused,
    liveTailEnabled,
    retry,
    session,
    sessionId,
    workspaceId,
  } = useSessionWindowController(windowId);
  useSessionFindRoute(windowId, sessionId, computerId);

  if (deletedLocally || sessionId === null) {
    return <SessionWindowEmpty windowId={windowId} />;
  }
  if (agentName === null) {
    return <SessionWindowEmpty windowId={windowId} />;
  }
  if (crossesWorkspace) {
    return (
      <SessionWindowNotice
        title={m.shell_apps_this_session_is_outside_the_current_project({}, { locale })}
      />
    );
  }
  if (foreign.status === "found") {
    return (
      <SessionProfileOwnerNotice
        agentName={agentName}
        liveTailEnabled={effectiveLiveTailEnabled}
        owner={foreign.owner}
        session={foreign.session}
        windowId={windowId}
      />
    );
  }
  if (foreign.status === "loading") {
    return (
      <SessionWindowBody>
        <SessionWindowView
          windowId={windowId}
          name={agentName}
          id={sessionId}
          workspaceId={workspaceId ?? ""}
          session={undefined}
          focused={focused}
          liveTailEnabled={liveTailEnabled}
          isLoading
          error={null}
        />
      </SessionWindowBody>
    );
  }
  if (foreign.status === "error") {
    return (
      <SessionWindowNotice
        title={m.shell_apps_couldnt_open_this_session({}, { locale })}
        detail={foreign.error.message}
      />
    );
  }
  if (workspaceId === null) {
    return (
      <SessionWindowNotice
        title={m.shell_apps_this_sessions_project_isnt_available_right_now({}, { locale })}
        detail={error?.message}
      />
    );
  }

  return (
    <ComputerScopeContext key={computerId} value={computerId}>
      <SessionWindowBody>
        <SessionWindowView
          windowId={windowId}
          name={agentName}
          id={sessionId}
          workspaceId={workspaceId}
          session={session}
          focused={focused}
          liveTailEnabled={effectiveLiveTailEnabled}
          isLoading={isLoading}
          error={error}
          onRetry={retry}
          retrying={isFetching}
        />
      </SessionWindowBody>
    </ComputerScopeContext>
  );
}

/** The frame every session view fills, loading or loaded, so the two share one geometry. */
function SessionWindowBody({ children }: { children: React.ReactNode }) {
  return <div className="flex min-h-full min-w-0 flex-col">{children}</div>;
}
