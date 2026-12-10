import { useEffect, useEffectEvent, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";

import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";

import {
  SessionMoveFollowContext,
  SessionMoveToComputerContext,
  type SessionMoveFollowRequest,
  type SessionMoveToComputerRequest,
} from "../contexts/session-move-to-computer-context-value";
import { useSessionMoveArrival } from "../hooks/use-session-move-arrival";
import { useSessionMoveToComputerHost } from "../hooks/use-session-move-to-computer-host";
import { sessionMoveStatusOptions } from "../lib/session-move-query-options";
import { sessionCanMoveToComputer } from "../lib/session-move-state";
import { subscribeSessionMoveToComputer } from "../lib/session-move-to-computer-request";
import type { SessionPayload } from "../types";
import { SessionMoveAccessDialogView } from "./session-move-access-dialog-view";
import { SessionMoveToComputerDialog } from "./session-move-to-computer-dialog";

export interface SessionMoveToComputerHostProps {
  /** The focused window's session: the palette's "Continue on another computer…" reaches it. */
  paletteSession?: SessionPayload | null;
  /** Retargets the window to the new copy once the move lands (`_uiux.md` S8). */
  openInThisWindow?: (session: SessionPayload) => void;
  children?: ReactNode;
}

/**
 * Mounts "Continue on another computer" once for a surface and hands its entry points (row menus,
 * the topbar status line and the palette) the request through context. A browser on a hosted route
 * never starts a move, so it gets no request and the menu hides the verb (`_uiux.md` S1, D-R1-1).
 */
export function SessionMoveToComputerHost({
  paletteSession,
  openInThisWindow,
  children,
}: SessionMoveToComputerHostProps) {
  const host = useSessionMoveToComputerHost();
  const { target, open, setOpen, request } = host;
  const hosted = isHostedBrowserMode();
  const [followed, setFollowed] = useState<SessionMoveFollowRequest | null>(null);
  return (
    <SessionMoveToComputerContext value={hosted ? null : request}>
      {!hosted && paletteSession && sessionCanMoveToComputer(paletteSession) ? (
        <SessionMoveToComputerPaletteListener request={request} session={paletteSession} />
      ) : null}
      {followed ? (
        <SessionMoveArrivalFollow
          follow={followed}
          key={followed.moveId}
          openInThisWindow={openInThisWindow}
        />
      ) : null}
      <SessionMoveFollowContext value={setFollowed}>{children}</SessionMoveFollowContext>
      {target && target.access ? (
        <SessionMoveAccessDialogView
          key={`access-${target.nonce}`}
          onAction={host.accessAction}
          onOpenChange={setOpen}
          open={open}
          pending={false}
          reason={target.access}
        />
      ) : null}
      {target && !target.access ? (
        <SessionMoveToComputerDialog
          key={target.nonce}
          openInThisWindow={openInThisWindow}
          onOpenChange={setOpen}
          onOpenComputers={host.openComputers}
          open={open}
          source={target.source}
          sourceComputer={target.computerId}
        />
      ) : null}
    </SessionMoveToComputerContext>
  );
}

/** The palette's request for the focused window's session. */
function SessionMoveToComputerPaletteListener({
  session,
  request,
}: {
  session: SessionPayload;
  request: SessionMoveToComputerRequest;
}) {
  const onRequest = useEffectEvent(() => request(session));
  useEffect(() => subscribeSessionMoveToComputer(session.id, () => onRequest()), [session.id]);
  return null;
}

/** Polls a move another surface started and retargets this window once it lands (S8). */
function SessionMoveArrivalFollow({
  follow,
  openInThisWindow,
}: {
  follow: SessionMoveFollowRequest;
  openInThisWindow?: (session: SessionPayload) => void;
}) {
  useQuery(sessionMoveStatusOptions(follow.moveId));
  useSessionMoveArrival({ ...follow, openInThisWindow }, follow.moveId);
  return null;
}
