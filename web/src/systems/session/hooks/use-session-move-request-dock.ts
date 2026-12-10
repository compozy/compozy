import { use, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";
import type { ComputerId } from "@/lib/computer-scope";

import { dismissSessionMoveRequest } from "../adapters/session-move-api";
import { SessionMoveFollowContext } from "../contexts/session-move-to-computer-context-value";
import { sessionKeys } from "../lib/query-keys";
import { sessionMoveRequestStatus } from "../lib/session-move-state";
import type { SessionMoveRequestStatus } from "../lib/session-move-view";
import type { ComputerMoveRequestPayload, SessionPayload } from "../types";
import { useSessionMoveAccess } from "./use-session-move-access";
import { useSessionMoveDialog } from "./use-session-move-dialog";

const ACCESS_ACTION = {
  upgrade: { error: "Moving sessions needs Compozy Pro.", label: "Upgrade" },
  link: {
    error: "Link this computer to your account to move sessions.",
    label: "Link this computer",
  },
} as const;

/**
 * The agent's move proposal docked above the composer (`_uiux.md` S6, ADR-007): it reads the same
 * preflight as the dialog, confirms inline, starts the move with the request id, and dismisses
 * through the controller. Pro and link refusals stay inside the card with their action (S11).
 */
export function useSessionMoveRequestDock(input: {
  session: SessionPayload;
  request: ComputerMoveRequestPayload;
  computerId: ComputerId;
  openInThisWindow?: (session: SessionPayload) => void;
}) {
  const { session, request, computerId } = input;
  const [confirming, setConfirming] = useState(false);
  const access = useSessionMoveAccess();
  const queryClient = useQueryClient();
  // The card unmounts before the move lands, so the window host follows the move it starts (S8).
  const follow = use(SessionMoveFollowContext);
  const onStarted = follow
    ? (moveId: string) => follow({ moveId, source: session, sourceComputer: computerId })
    : null;
  const dialog = useSessionMoveDialog({
    source: session,
    sourceComputer: computerId,
    requestId: request.request_id,
    preferredTarget: request.computer?.id ?? null,
    onClose: () => setConfirming(false),
    ...(onStarted ? { onStarted } : { openInThisWindow: input.openInThisWindow }),
  });
  const dismiss = useMutation({
    mutationFn: () =>
      dismissSessionMoveRequest(request.request_id, {
        computer: computerId,
        session_id: session.id,
      }),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: sessionKeys.forComputer(computerId).byIdRoot(session.id),
      });
    },
    onError: error =>
      toast.error(error instanceof Error ? error.message : "Couldn't dismiss the move request."),
  });

  const live = sessionMoveRequestStatus(request, session.computer_move);
  const reason = dialog.accessReason;
  let status: SessionMoveRequestStatus = live;
  if (reason || dialog.sessionRefusal || (live === "proposed" && dialog.preflightError)) {
    status = "refused";
  } else if (live === "proposed" && confirming) status = "confirming";
  const refusal = reason ? ACCESS_ACTION[reason] : null;
  return {
    status,
    dialog,
    error:
      dialog.preflightError ?? refusal?.error ?? dialog.sessionRefusal?.message ?? dialog.error,
    errorTone: refusal ? ("brand" as const) : ("destructive" as const),
    errorAction: refusal
      ? {
          label: refusal.label,
          onAction: reason === "upgrade" ? access.upgrade : access.openComputers,
        }
      : dialog.retryPreflight
        ? { label: "Try again", onAction: dialog.retryPreflight }
        : null,
    onConfirm: () => {
      if (status === "writers-changed") dialog.confirmWriters();
      else if (status === "confirming") dialog.submit();
      else setConfirming(true);
    },
    onBack: () => setConfirming(false),
    onDismiss: () => dismiss.mutate(),
    onCancelPending: dialog.cancelMove,
  };
}
