import { use, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { SessionForkContext } from "../contexts/session-fork-context-value";
import { sessionMoveChainOptions } from "../lib/session-move-query-options";
import {
  sessionMovedDestination,
  sessionMoveIsSealed,
  sessionMovedWorktreeReason,
  type SessionMoveChainParty,
} from "../lib/session-move-state";
import type { SessionMovedWorktreeReason, SessionMoveComputer } from "../lib/session-move-view";
import type { SessionPayload } from "../types";
import { useSessionMoveComputers } from "./use-session-move-computers";
import { useSessionMoveRetarget } from "./use-session-move-retarget";

export interface SessionMovedSlot {
  target: SessionMoveComputer & {
    /** The status of the computer "Open on" opens. */
    status: ReturnType<ReturnType<typeof useSessionMoveComputers>["status"]>;
    /** The session moved on from the target: the computer "Open on" opens instead. */
    openOn: SessionMoveComputer | null;
    /** The chain stopped early: the last location the resolver verified ("Last seen on"). */
    lastSeen: SessionMoveComputer | null;
  };
  sourceName: string;
  waiting: boolean;
  onOpen: () => void;
  onFork?: () => void;
  worktree: { reason: SessionMovedWorktreeReason; onRemove: () => void } | null;
  /** The remove-worktree dialog with the release preview (`_uiux.md` S10). */
  release: { open: boolean; setOpen: (open: boolean) => void };
}

/**
 * The sealed copy's composer slot (`_uiux.md` S5): the target as the registry knows it, and "Open
 * on" that retargets this window to where the controller resolves the chain now (C2, ADR-003 §6),
 * or to the last verified location when the chain stops. Fork goes through the host's Fork dialog.
 * "Remove worktree" opens its release preview when the source kept a worktree that no other
 * session shares. Null while the copy is not sealed.
 */
export function useSessionMovedSlot(
  session: SessionPayload,
  computerId: ComputerId,
  openInThisWindow?: (session: SessionPayload) => void
): SessionMovedSlot | null {
  const move = session.computer_move;
  const sealed = sessionMoveIsSealed(move);
  const computers = useSessionMoveComputers(sealed);
  const retarget = useSessionMoveRetarget(openInThisWindow);
  const queryClient = useQueryClient();
  const fork = use(SessionForkContext);
  const [releaseOpen, setReleaseOpen] = useState(false);
  const chainOptions = sessionMoveChainOptions(
    computerId,
    session.id,
    sealed && move?.phase === "moved"
  );
  const chain = useQuery(chainOptions);
  if (!sealed || !move) return null;
  const targetId = move.target.computer_id;
  const destination = sessionMovedDestination(move, chain.data);
  const reason = sessionMovedWorktreeReason(move);
  const canRemove = reason !== null && reason !== "shared";
  const named = (party: SessionMoveChainParty) =>
    computers.computer(computers.scope(party.computerId), party.computerName);
  const beyondTarget =
    destination.computerId !== targetId || destination.sessionId !== move.target.session_id;
  // C2: the click resolves the chain again and opens what that answer names, so a banner that
  // stayed open across a later hop never opens a superseded copy.
  const open = async () => {
    const fresh = await queryClient.fetchQuery(chainOptions).catch(() => chain.data);
    const at = sessionMovedDestination(move, fresh);
    await retarget({ computerId: computers.scope(at.computerId), sessionId: at.sessionId });
  };
  return {
    target: {
      ...computers.computer(computers.scope(targetId), move.target.computer_name),
      status: computers.status(destination.computerId),
      openOn: beyondTarget ? named(destination) : null,
      lastSeen: destination.lastSeen ? named(destination.lastSeen) : null,
    },
    sourceName: computers.computer(computerId, move.source.computer_name).name,
    waiting: move.phase === "committed",
    onOpen: () => void open(),
    ...(fork ? { onFork: () => fork(session) } : {}),
    // A shared worktree stays: another session still runs in it, so no Remove is offered.
    worktree: reason && canRemove ? { reason, onRemove: () => setReleaseOpen(true) } : null,
    release: { open: releaseOpen, setOpen: setReleaseOpen },
  };
}
