import type { ComputerId } from "@/lib/computer-scope";
import {
  AgentMoveHost,
  AgentMoveRow,
  AlwaysOnCompanionPanel,
  SessionLinkDialogHost,
  SessionMoveComposerSlot,
  SupersededNotice,
  type SessionPayload,
} from "@/systems/session";

import { SessionPullRequestExitSurface } from "./session-pull-request-exit-surface";
import { SessionRemoteComposerBanner } from "./session-window-notices";
import { SessionWindowClearDialog, SessionWindowRowDialogs } from "./session-window-row-dialogs";
import type { useSessionWindowDerivedSessions } from "./hooks/use-session-window-derived-sessions";
import type { useSessionWindowPage } from "./hooks/use-session-window-page";

type PageState = ReturnType<typeof useSessionWindowPage>["page"];
type DeriveState = ReturnType<typeof useSessionWindowDerivedSessions>["derive"];

export function SessionWindowCompanionSlot({
  session,
  agentName,
  computerId,
  alwaysOnInstance,
  alwaysOnInstanceKnown,
  agentMove,
  readOnly,
  onClose,
}: {
  session: SessionPayload;
  agentName: string;
  computerId: ComputerId;
  alwaysOnInstance: PageState["alwaysOnInstance"];
  alwaysOnInstanceKnown: boolean;
  agentMove: PageState["agentMove"];
  readOnly: boolean;
  onClose?: () => void;
}) {
  const archived = Boolean(session.instance_id && alwaysOnInstanceKnown && !alwaysOnInstance);
  if (!alwaysOnInstance && !archived) return null;
  return (
    <AlwaysOnCompanionPanel
      session={session}
      archived={archived}
      computerId={computerId}
      fallbackLabel={agentName}
      instance={alwaysOnInstance}
      moveNotice={agentMove.notice}
      onClose={() => onClose?.()}
      readOnly={readOnly || archived}
    />
  );
}

export function SessionWindowTrailingBanners({
  session,
  computerId,
  sidebar,
  derive,
  successorId,
  agentMove,
  remoteEntitlementPausedComputerName,
  remoteOfflineComputerName,
}: {
  session: SessionPayload;
  computerId: ComputerId;
  sidebar: PageState["sidebar"];
  derive: DeriveState;
  successorId: string | null;
  agentMove: PageState["agentMove"];
  remoteEntitlementPausedComputerName: string | null;
  remoteOfflineComputerName: string | null;
}) {
  // No action of the row works until the other computer answers this client again.
  const reachable =
    remoteOfflineComputerName === null && remoteEntitlementPausedComputerName === null;
  return (
    <>
      <SessionMoveComposerSlot
        computerId={computerId}
        openInThisWindow={sidebar.onSelectSession}
        session={session}
      />
      <SessionRemoteComposerBanner
        entitlementPausedComputerName={remoteEntitlementPausedComputerName}
        offlineComputerName={remoteOfflineComputerName}
      />
      {reachable ? (
        <AgentMoveRow
          computerId={computerId}
          openInThisWindow={sidebar.onSelectSession}
          state={agentMove}
        />
      ) : null}
      {successorId ? (
        <SupersededNotice
          onOpenCurrent={() => {
            if (session.replaced_by_session_id) derive.onOpenOriginSource(successorId);
            else sidebar.onSelectSession({ ...session, id: successorId });
          }}
        />
      ) : null}
    </>
  );
}

export function SessionWindowDialogs({
  focused,
  session,
  sessionId,
  workspaceId,
  workspaceName,
  computerId,
  openSession,
  page,
}: {
  focused: boolean;
  session: SessionPayload;
  sessionId: string;
  workspaceId: string;
  workspaceName: string;
  computerId: ComputerId;
  openSession: (sessionId: string) => void;
  page: PageState;
}) {
  return (
    <>
      <SessionPullRequestExitSurface model={page.pullRequestExitSurface} />
      <SessionLinkDialogHost
        focused={focused}
        profile={session.profile_name}
        sessionId={sessionId}
        workspaceId={workspaceId}
        workspaceName={workspaceName}
      />
      <SessionWindowRowDialogs sidebar={page.sidebar} />
      <AgentMoveHost
        computerId={computerId}
        focused={focused}
        openInThisWindow={page.sidebar.onSelectSession}
        openSession={openSession}
        state={page.agentMove}
      />
      <SessionWindowClearDialog clearDialog={page.clearDialog} controls={page.controls} />
    </>
  );
}
