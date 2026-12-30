import type { ComputerId } from "@/lib/computer-scope";
import {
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
  readOnly,
  onClose,
}: {
  session: SessionPayload;
  agentName: string;
  computerId: ComputerId;
  alwaysOnInstance: PageState["alwaysOnInstance"];
  alwaysOnInstanceKnown: boolean;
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
  remoteEntitlementPausedComputerName,
  remoteOfflineComputerName,
}: {
  session: SessionPayload;
  computerId: ComputerId;
  sidebar: PageState["sidebar"];
  derive: DeriveState;
  successorId: string | null;
  remoteEntitlementPausedComputerName: string | null;
  remoteOfflineComputerName: string | null;
}) {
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
  page,
}: {
  focused: boolean;
  session: SessionPayload;
  sessionId: string;
  workspaceId: string;
  workspaceName: string;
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
      <SessionWindowClearDialog clearDialog={page.clearDialog} controls={page.controls} />
    </>
  );
}
