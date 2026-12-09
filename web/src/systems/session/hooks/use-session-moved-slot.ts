import { use, useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { SessionForkContext } from "../contexts/session-fork-context-value";
import { sessionMoveIsSealed, sessionMovedWorktreeReason } from "../lib/session-move-state";
import type { SessionMovedWorktreeReason, SessionMoveComputer } from "../lib/session-move-view";
import type { SessionPayload } from "../types";
import { useSessionMoveComputers } from "./use-session-move-computers";
import { useSessionMoveRetarget } from "./use-session-move-retarget";

export interface SessionMovedSlot {
  target: SessionMoveComputer & {
    status: ReturnType<ReturnType<typeof useSessionMoveComputers>["status"]>;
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
 * The sealed copy's composer slot (`_uiux.md` S5): the target as the registry knows it, "Open on
 * {B}" that retargets this window, Fork through the host's Fork dialog, and "Remove worktree" with
 * its release preview when the source kept a worktree that no other session shares. Null while the
 * copy is not sealed.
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
  const fork = use(SessionForkContext);
  const [releaseOpen, setReleaseOpen] = useState(false);
  if (!sealed || !move) return null;
  const targetId = move.target.computer_id;
  const reason = sessionMovedWorktreeReason(move);
  const canRemove = reason !== null && reason !== "shared";
  return {
    target: {
      ...computers.computer(computers.scope(targetId), move.target.computer_name),
      status: computers.status(targetId),
    },
    sourceName: computers.computer(computerId, move.source.computer_name).name,
    waiting: move.phase === "committed",
    onOpen: () =>
      void retarget({ computerId: computers.scope(targetId), sessionId: move.target.session_id }),
    ...(fork ? { onFork: () => fork(session) } : {}),
    // A shared worktree stays: another session still runs in it, so no Remove is offered.
    worktree: reason && canRemove ? { reason, onRemove: () => setReleaseOpen(true) } : null,
    release: { open: releaseOpen, setOpen: setReleaseOpen },
  };
}
