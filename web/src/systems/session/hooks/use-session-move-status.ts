import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { use } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";
import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";

import { cancelSessionMove } from "../adapters/session-move-api";
import { SessionMoveToComputerContext } from "../contexts/session-move-to-computer-context-value";
import { invalidateSessionMoveQueries } from "../lib/session-move-query-options";
import { sessionMovedTargetName, sessionMoveStatusPhase } from "../lib/session-move-state";
import type { SessionMoveStatusPhase } from "../lib/session-move-view";
import { sessionComputerOf } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";

/** The status line's move word: the same shape `SessionStatusLine` takes as `move`. */
export interface SessionMoveStatusWord {
  phase: SessionMoveStatusPhase;
  targetName: string;
  onAction?: () => void;
}

/**
 * The status line words of a move (`_uiux.md` S3, S8) and their actions: Cancel while the move
 * waits for the turn, Review when the writers changed. A browser on a hosted route shows the words
 * without actions (D-R1-1).
 */
export function useSessionMoveStatus(session: SessionPayload): {
  move: SessionMoveStatusWord | null;
  movedTo: string | null;
} {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const request = use(SessionMoveToComputerContext);
  const cancel = useMutation({
    mutationFn: (moveId: string) => cancelSessionMove(moveId),
    onSuccess: () =>
      invalidateSessionMoveQueries(
        queryClient,
        {
          computerId: sessionComputerOf(session),
          sessionId: session.id,
          workspaceId: session.workspace_id,
        },
        null
      ),
    onError: error =>
      toast.error(
        error instanceof Error
          ? error.message
          : m.session_actions_couldnt_cancel_the_move({}, { locale })
      ),
  });
  const computerMove = session.computer_move;
  const phase = sessionMoveStatusPhase(computerMove);
  const operator = !isHostedBrowserMode();
  let onAction: (() => void) | undefined;
  if (operator && phase === "after-turn" && computerMove) {
    onAction = () => cancel.mutate(computerMove.move_id);
  } else if (operator && phase === "review" && request) {
    onAction = () => request(session);
  }
  return {
    move:
      phase && computerMove
        ? {
            phase,
            targetName: computerMove.target.computer_name,
            ...(onAction ? { onAction } : {}),
          }
        : null,
    movedTo: sessionMovedTargetName(computerMove),
  };
}
