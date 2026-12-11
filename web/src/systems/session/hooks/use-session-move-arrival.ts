import { useEffect, useEffectEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionMoveStatusResponse } from "../adapters/session-move-api";
import {
  invalidateSessionMoveQueries,
  subscribeSessionMoveArrival,
} from "../lib/session-move-query-options";
import type { SessionPayload } from "../types";
import { useSessionMoveComputers } from "./use-session-move-computers";
import { useSessionMoveRetarget } from "./use-session-move-retarget";

export interface SessionMoveArrivalInput {
  source: SessionPayload;
  sourceComputer: ComputerId;
  openInThisWindow?: (session: SessionPayload) => void;
}

/**
 * Follows one move until it lands (`_uiux.md` S8): it rereads both sides and retargets the window
 * that started the move to the new copy. The status poll that feeds it belongs to the caller.
 */
export function useSessionMoveArrival(input: SessionMoveArrivalInput, moveId: string | null) {
  const queryClient = useQueryClient();
  const { scope } = useSessionMoveComputers();
  const retarget = useSessionMoveRetarget(input.openInThisWindow);
  const followMovedSession = useEffectEvent((move: SessionMoveStatusResponse) => {
    const target = {
      computerId: scope(move.target.computer_id),
      sessionId: move.target.session_id,
    };
    void invalidateSessionMoveQueries(
      queryClient,
      {
        computerId: input.sourceComputer,
        sessionId: input.source.id,
        workspaceId: input.source.workspace_id,
      },
      target
    );
    void retarget(target);
  });
  useEffect(() => {
    if (!moveId) return;
    return subscribeSessionMoveArrival(queryClient, moveId, move => followMovedSession(move));
  }, [moveId, queryClient]);
}
