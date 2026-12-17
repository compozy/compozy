import { useEffect, useEffectEvent, type ReactNode } from "react";

import { useProfiles } from "@/systems/profiles";

import { sessionDeriveWorkspaceId } from "../adapters/session-workspace-path";
import { SessionDeriveContext } from "../contexts/session-derive-context-value";
import { SessionForkContext } from "../contexts/session-fork-context-value";
import { SessionMenuSourceContext } from "../contexts/session-menu-source-context-value";
import {
  SessionSameSetupContext,
  type SessionSameSetupRequest,
} from "../contexts/session-same-setup-context-value";
import {
  SessionProfileMoveContext,
  type SessionProfileMoveHandle,
  type SessionProfileMoveTarget,
} from "../contexts/session-profile-move-context-value";
import type { SessionDeriveHostState } from "../hooks/use-session-derive-host";
import { openDerivedChild, type SessionDerivePlacementHandlers } from "../hooks/use-session-derive";
import { useSessionSameSetup } from "../hooks/use-session-same-setup";
import { subscribeSessionSameSetup } from "../lib/session-same-setup-request";
import { sessionSameSetupOffered } from "../lib/session-same-setup";
import type { SessionPayload } from "../types";
import { SessionContinueDialog } from "./session-continue-dialog";
import { SessionForkDialog } from "./session-fork-dialog";
import { SessionMenuSource } from "./session-menu-source";
import { SessionMoveToComputerHost } from "./session-move-to-computer-host";
import { SessionProfileMoveDialog } from "./session-profile-move-dialog";
import { SessionLabelPickerHost } from "./session-labels/session-label-picker-host";

export interface SessionDeriveHostProps extends SessionDerivePlacementHandlers {
  host: SessionDeriveHostState;
  openReplacement?: (child: SessionPayload, source: SessionPayload) => void;
  /**
   * The window shows this session and has focus: the palette's "New session with same setup"
   * reaches it. Absent where the host is not a focused session window.
   */
  paletteSession?: SessionPayload | null;
  /**
   * The focused window's session for the palette's "Continue on another computer…". Unlike same
   * setup, a move also starts from a remote window. Defaults to `paletteSession`.
   */
  paletteMoveSession?: SessionPayload | null;
  children?: ReactNode;
}

/**
 * Mounts the Continue, Fork, Move to profile and Continue on another computer dialogs once for a surface and
 * hands their entry points (row menus, the provider-error marker, "Fork from
 * here") the request functions through context. Placement stays with the host:
 * only it knows which window "this" one is. Session menus under it read their
 * linked work and folder layout through `SessionMenuSource`. "New session with same setup" has no
 * dialog: it starts at once and lands in this window, like a fork.
 */
export function SessionDeriveHost({
  host,
  openInNewWindow,
  openReplacement,
  openInThisWindow,
  paletteSession,
  paletteMoveSession = paletteSession,
  children,
}: SessionDeriveHostProps) {
  const sameSetup = useSessionSameSetup();
  const { target } = host;
  const placement = { openInNewWindow, openInThisWindow };
  const workspaceId = sessionDeriveWorkspaceId(target?.source, host.workspaceId);
  const profiles = useProfiles();
  const targets: SessionProfileMoveTarget[] = [];
  for (const profile of profiles.data ?? []) {
    if (profile.state === "active") targets.push({ id: profile.id, name: profile.name });
  }
  const profileMove: SessionProfileMoveHandle = { targets, request: host.requestProfileMove };
  const requestSameSetup: SessionSameSetupRequest = source =>
    sameSetup.start(source, child => openDerivedChild(child, "this-window", placement));
  return (
    <SessionSameSetupContext value={requestSameSetup}>
      {paletteSession && sessionSameSetupOffered(paletteSession) ? (
        <SessionSameSetupPaletteListener request={requestSameSetup} session={paletteSession} />
      ) : null}
      <SessionDeriveDialogs
        host={host}
        openReplacement={openReplacement}
        placement={placement}
        profileMove={profileMove}
        workspaceId={workspaceId}
      >
        <SessionMoveToComputerHost
          openInThisWindow={openInThisWindow}
          paletteSession={paletteMoveSession}
        >
          <SessionLabelPickerHost>{children}</SessionLabelPickerHost>
        </SessionMoveToComputerHost>
      </SessionDeriveDialogs>
    </SessionSameSetupContext>
  );
}

/** The palette's request for the focused window's session. */
function SessionSameSetupPaletteListener({
  session,
  request,
}: {
  session: SessionPayload;
  request: SessionSameSetupRequest;
}) {
  const onRequest = useEffectEvent(() => request(session));
  useEffect(() => subscribeSessionSameSetup(session.id, () => onRequest()), [session.id]);
  return null;
}

function SessionDeriveDialogs({
  host,
  placement,
  profileMove,
  workspaceId,
  openReplacement,
  children,
}: {
  host: SessionDeriveHostState;
  placement: SessionDerivePlacementHandlers;
  openReplacement?: SessionDeriveHostProps["openReplacement"];
  profileMove: SessionProfileMoveHandle;
  workspaceId: string;
  children?: ReactNode;
}) {
  const { target } = host;
  return (
    <SessionDeriveContext value={host.request}>
      <SessionForkContext value={host.requestFork}>
        <SessionProfileMoveContext value={profileMove}>
          <SessionMenuSourceContext value={SessionMenuSource}>{children}</SessionMenuSourceContext>
          {target?.kind === "continue" ? (
            <SessionContinueDialog
              key={target.nonce}
              onOpenChange={host.setOpen}
              open={host.open}
              placement={{
                ...placement,
                ...(openReplacement
                  ? { openInThisWindow: child => openReplacement(child, target.source) }
                  : {}),
              }}
              source={target.source}
              workspaceId={workspaceId}
            />
          ) : null}
          {target?.kind === "fork" ? (
            <SessionForkDialog
              key={target.nonce}
              onOpenChange={host.setOpen}
              open={host.open}
              placement={placement}
              point={target.point ?? null}
              source={target.source}
              workspaceId={workspaceId}
            />
          ) : null}
          {target?.kind === "profile-move" && target.profile ? (
            <SessionProfileMoveDialog
              key={target.nonce}
              onOpenChange={host.setOpen}
              open={host.open}
              source={target.source}
              target={target.profile}
            />
          ) : null}
        </SessionProfileMoveContext>
      </SessionForkContext>
    </SessionDeriveContext>
  );
}
