import { useState } from "react";

import type { ForkSessionRequest } from "../adapters/session-derive-api";
import { SessionApiError } from "../adapters/session-api-errors";
import type { SessionForkPoint } from "../contexts/session-fork-context-value";
import type { SessionPayload } from "../types";
import {
  landDerivedSession,
  sessionDeriveFailureText,
  type SessionDerivePlacement,
  type SessionDerivePlacementHandlers,
  useSessionDeriveAbort,
  useSessionDeriveIdempotencyKey,
  useSessionDerivePreview,
  useSessionFork,
} from "./use-session-derive";
import { useSessionDeriveCommittedChild } from "./use-session-derive-committed-child";
import { forkMovedPreviewOf } from "../adapters/session-move-pending-api";
import { sessionForkMovedCopy } from "../lib/session-move-fork";

export const SESSION_FORK_TURN_UNSETTLED = "That turn hasn't settled yet.";
export const SESSION_FORK_FENCE_CONFLICT =
  "Transcript changed — reopen to fork from the current state.";

/** A fork always lands in this window; a host without a session window opens it in its own. */
const FORK_PLACEMENT: SessionDerivePlacement = "this-window";

const CHILD_DELETED_MESSAGE =
  "The session this request already created was deleted. Nothing new was created.";

/** Why the last submit was refused: the two drawn refusals, or the daemon's own words. */
type ForkRefusal =
  | { kind: "turn_unsettled" }
  | { kind: "fence_conflict" }
  | { kind: "message"; text: string };

function refusalText(refusal: ForkRefusal | null): string | null {
  if (refusal?.kind === "fence_conflict") return SESSION_FORK_FENCE_CONFLICT;
  if (refusal?.kind === "message") return refusal.text;
  return null;
}

/** `null` when the operator left: nothing is drawn. */
function forkRefusal(error: Error): ForkRefusal | null {
  if (error instanceof SessionApiError) {
    if (error.code === "session_turn_in_progress") return { kind: "turn_unsettled" };
    if (error.code === "session_fence_conflict") return { kind: "fence_conflict" };
  }
  const text = sessionDeriveFailureText(error);
  return text === null ? null : { kind: "message", text };
}

export interface UseSessionForkDialogInput {
  source: SessionPayload;
  workspaceId: string;
  open: boolean;
  /** Fork from here; `null` forks the whole session. */
  point: SessionForkPoint | null;
  onClose: () => void;
  placement: SessionDerivePlacementHandlers;
}

/**
 * Fork-dialog state: the locked agent, the measured preview (with the daemon's
 * cut and native decision), and the submit, which lands the child in this window.
 * The transcript fences the preview was read at go with the request, so the
 * child is forked from what the dialog showed or refused as changed. When the
 * measurement failed or timed out the fork still goes, without fences: the
 * daemon forks the transcript as it is then and refuses an unsettled cut itself.
 * The submit is bounded and `cancel` stops waiting, so the dialog never traps.
 */
export function useSessionForkDialog({
  source,
  workspaceId,
  open,
  point,
  onClose,
  placement: handlers,
}: UseSessionForkDialogInput) {
  const [refusal, setRefusal] = useState<ForkRefusal | null>(null);
  const idempotencyKey = useSessionDeriveIdempotencyKey();
  const messageId = point?.messageId.trim() ?? "";
  const preview = useSessionDerivePreview(workspaceId, source.id, {
    enabled: open,
    ...(messageId ? { messageId } : {}),
  });
  const mutation = useSessionFork();
  const abort = useSessionDeriveAbort();
  const committedChild = useSessionDeriveCommittedChild({
    workspaceId,
    placement: FORK_PLACEMENT,
    handlers,
    onClose,
  });

  const measured = preview.view.state === "ready" || preview.view.state === "truncated";
  const cutUnsettled =
    preview.preview?.cut?.turn_settled === false || refusal?.kind === "turn_unsettled";
  const fenceConflict = refusal?.kind === "fence_conflict";
  const isSubmitting = mutation.isPending;
  const canSubmit = !isSubmitting && preview.settled && !cutUnsettled && !fenceConflict;
  // Only the whole-session point can clone natively; the daemon already says
  // false for a cut, the dialog does not second-guess either way.
  const nativeClone = measured && preview.preview?.native_fork_possible === true;

  /** Posts the fork the dialog measured and lands the child in this window. */
  const submit = () => {
    const measuredPreview = preview.preview;
    if (!canSubmit) return;
    // A running source moves its fences with every event; the snapshot already
    // leaves the in-flight turn out, so pinning them would refuse every submit.
    const fences =
      !measuredPreview || measuredPreview.source_turn_in_progress
        ? {}
        : {
            expected_epoch: measuredPreview.transcript.epoch,
            expected_generation: measuredPreview.transcript.generation,
            expected_max_sequence: measuredPreview.transcript.max_sequence,
          };
    const request: ForkSessionRequest = {
      idempotency_key: idempotencyKey,
      ...(messageId ? { message_id: messageId } : {}),
      ...fences,
    };
    setRefusal(null);
    mutation.mutate(
      { workspaceId, sourceId: source.id, request, signal: abort.next() },
      {
        onSuccess: result => {
          if (result.derived.child_deleted || !result.session) {
            setRefusal({ kind: "message", text: CHILD_DELETED_MESSAGE });
            return;
          }
          onClose();
          landDerivedSession(result, FORK_PLACEMENT, handlers);
        },
        onError: error => {
          committedChild.noteFailure(error);
          setRefusal(forkRefusal(error));
        },
      }
    );
  };

  /** Stops waiting on a running submit; the dialog then closes like any cancel. */
  const cancel = () => {
    abort.cancel();
    mutation.reset();
  };

  return {
    agentName: source.agent_name.trim(),
    provider: source.runtime.effective?.provider.trim() ?? "",
    previewView: preview.view,
    retryPreview: preview.retry,
    nativeClone,
    previewRefusal: cutUnsettled ? SESSION_FORK_TURN_UNSETTLED : null,
    submitError: refusalText(refusal),
    fenceConflict,
    isSubmitting,
    canSubmit,
    submit,
    cancel,
    committedChild,
    moved: sessionForkMovedCopy(source, forkMovedPreviewOf(preview.preview)),
  };
}

export type SessionForkDialogModel = ReturnType<typeof useSessionForkDialog>;
