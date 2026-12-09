import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionMoveToComputerRequest } from "../contexts/session-move-to-computer-context-value";
import type { SessionMoveAccessReason } from "../lib/session-move-preflight-view";
import { sessionComputerOf } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";
import { useSessionMoveAccess } from "./use-session-move-access";
import { useSessionMoveComputers } from "./use-session-move-computers";
import { useSessionMoveRetarget } from "./use-session-move-retarget";

export interface SessionMoveHostTarget {
  source: SessionPayload;
  computerId: ComputerId;
  /** Each open starts fresh: a new preflight and a new idempotency key. */
  nonce: number;
  /** The Pro or link prompt this open shows instead of the dialog (`_uiux.md` S11). */
  access: SessionMoveAccessReason | null;
}

/**
 * The move host's open state. The entry follows `sessionMoveEntry`: without Pro the request opens
 * the upgrade prompt, on an unlinked computer the link prompt, else the dialog. A preflight that
 * refuses for the same reasons switches the open dialog to that prompt.
 */
export function useSessionMoveToComputerHost(openInThisWindow?: (session: SessionPayload) => void) {
  const [target, setTarget] = useState<SessionMoveHostTarget | null>(null);
  const [open, setOpen] = useState(false);
  const computers = useSessionMoveComputers();
  const access = useSessionMoveAccess();
  const retarget = useSessionMoveRetarget(openInThisWindow);
  const request: SessionMoveToComputerRequest = source => {
    const entry = computers.entry;
    setTarget(previous => ({
      source,
      computerId: sessionComputerOf(source),
      nonce: (previous?.nonce ?? 0) + 1,
      access: entry === "upgrade" || entry === "link" ? entry : null,
    }));
    setOpen(true);
  };
  return {
    target,
    open,
    setOpen,
    request,
    showAccess: (reason: SessionMoveAccessReason) =>
      setTarget(previous => (previous ? { ...previous, access: reason } : previous)),
    accessAction: () => {
      setOpen(false);
      if (target?.access === "upgrade") access.upgrade();
      else access.openComputers();
    },
    moved: (moved: { computerId: ComputerId; sessionId: string }) => {
      setOpen(false);
      void retarget(moved);
    },
    openComputers: () => {
      setOpen(false);
      access.openComputers();
    },
  };
}
