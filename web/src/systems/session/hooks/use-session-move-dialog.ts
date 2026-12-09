import { useEffect, useEffectEvent, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";
import type { ComputerId } from "@/lib/computer-scope";
import { createClientId } from "@/lib/client-id";

import {
  SessionMoveApiError,
  type SessionMovePreflightResponse,
} from "../adapters/session-move-api";
import {
  preflightReleasePreview,
  sessionMoveChangedRevision,
  sessionMoveChangedWriters,
} from "../adapters/session-move-pending-api";
import { sessionMoveDialogModel, sessionMoveInitialTarget } from "../lib/session-move-dialog-model";
import {
  sessionMoveAccessReason,
  sessionMoveCaptureView,
  sessionMoveIgnoredFacts,
  sessionMoveMonitorsCancelled,
  sessionMovePreflightWriters,
  sessionMovePullRequestLabel,
  sessionMoveTargetRows,
  type SessionMoveAccessReason,
} from "../lib/session-move-preflight-view";
import { sessionMoveProgressView } from "../lib/session-move-progress-view";
import {
  invalidateSessionMoveQueries,
  sessionMovePreflightOptions,
} from "../lib/session-move-query-options";
import { sessionMoveWriters } from "../lib/session-move-state";
import type { SessionMoveDialogPhase, SessionMoveWritersNotice } from "../lib/session-move-view";
import { hasActivePrompt } from "../lib/session-running";
import type { ComputerMoveWriterPayload, SessionPayload } from "../types";
import { useSessionMoveComputers } from "./use-session-move-computers";
import { useSessionMoveRun } from "./use-session-move-run";

export interface UseSessionMoveDialogInput {
  source: SessionPayload;
  sourceComputer: ComputerId;
  /** The agent's proposal card this move confirms (S6), and the computer it named. */
  requestId?: string | null;
  preferredTarget?: string | null;
  onClose: () => void;
  /** Preflight refused for Pro or link: the host shows that prompt instead (`_uiux.md` S11). */
  onAccess: (reason: SessionMoveAccessReason) => void;
  /** The move reached `moved`: the host retargets the window to the new copy (`_uiux.md` S8). */
  onMoved: (moved: { computerId: ComputerId; sessionId: string }) => void;
}

interface DialogDraft {
  choice: string | null;
  message: string;
  moveId: string | null;
  notice: SessionMoveWritersNotice | null;
  /** The fresh list after `409 move_writers_changed` at start. */
  writers: readonly ComputerMoveWriterPayload[] | null;
  /** The review list after a stale confirm: its revision and the list on screen. */
  review: { revision: number; writers: readonly ComputerMoveWriterPayload[] } | null;
}

const EMPTY_DRAFT: DialogDraft = {
  choice: null,
  message: "",
  moveId: null,
  notice: null,
  writers: null,
  review: null,
};

/** The source move this dialog follows: an open hop on this session that has not settled. */
function openSourceMoveId(source: SessionPayload): string | null {
  const move = source.computer_move;
  if (move?.role !== "source" || move.phase === "aborted" || move.phase === "moved") return null;
  return move.move_id;
}

function releaseInput(response: SessionMovePreflightResponse | undefined, targetId: string | null) {
  const target = response?.targets.find(entry => entry.computer_id === targetId);
  const preview = target ? preflightReleasePreview(target) : null;
  return preview
    ? { worktree_id: preview.worktreeId, preview_digest: preview.previewDigest }
    : null;
}

/**
 * The move dialog's container state (`_uiux.md` S2, S3): the preflight read, the chosen computer,
 * the start request with its refusals, the step list while the move runs, the writers review, and
 * the retarget once the move lands.
 */
export function useSessionMoveDialog(input: UseSessionMoveDialogInput) {
  const { source, sourceComputer } = input;
  const queryClient = useQueryClient();
  const [draft, setDraft] = useState<DialogDraft>(EMPTY_DRAFT);
  const computers = useSessionMoveComputers();
  const preflight = useQuery(sessionMovePreflightOptions(sourceComputer, source.id));
  const moveId = draft.moveId ?? openSourceMoveId(source);
  const run = useSessionMoveRun(moveId);

  const response = preflight.data;
  const accessReason = sessionMoveAccessReason(response?.refusal?.code);
  const rows = response ? sessionMoveTargetRows(response, computers.mark) : [];
  const preferred = input.preferredTarget ?? null;
  const selectedId = draft.choice ?? sessionMoveInitialTarget(rows, preferred);
  const model = sessionMoveDialogModel({
    targets: rows,
    selectedId,
    ignored: sessionMoveIgnoredFacts(response?.capture),
    turnRunning: hasActivePrompt(source),
    pullRequestLabel: response ? sessionMovePullRequestLabel(response) : null,
    monitorsCancelled: response ? sessionMoveMonitorsCancelled(response) : 0,
  });
  const preflightWriters = response?.writers ?? [];
  const startWriters = draft.writers ?? preflightWriters;
  const progress = run.status.data ? sessionMoveProgressView(run.status.data) : null;
  const sourceMove = source.computer_move;
  const reviewWriters =
    draft.review?.writers ??
    (sourceMove?.move_id === moveId && sourceMove?.pending_reason === "writers_changed"
      ? (sourceMove.writers?.current ?? null)
      : null);
  const reviewRevision = draft.review?.revision ?? sourceMove?.writers?.revision ?? 0;
  const statusPending = run.status.data?.phase === "pending" || run.status.data === undefined;
  let phase: SessionMoveDialogPhase = "choose";
  if (moveId && reviewWriters && statusPending) phase = "writers-changed";
  else if (moveId && progress?.failed) phase = "failed";
  else if (moveId) phase = "progress";

  const moved = progress?.moved === true ? run.status.data : undefined;
  const onMoved = useEffectEvent(() => {
    if (!moved) return;
    const target = {
      computerId: computers.scope(moved.target.computer_id),
      sessionId: moved.target.session_id,
    };
    void invalidateSessionMoveQueries(
      queryClient,
      { computerId: sourceComputer, sessionId: source.id, workspaceId: source.workspace_id },
      target
    );
    input.onMoved(target);
  });
  useEffect(() => {
    if (moved?.move_id) onMoved();
  }, [moved?.move_id]);

  const onAccess = useEffectEvent(() => {
    if (accessReason) input.onAccess(accessReason);
  });
  useEffect(() => {
    if (accessReason) onAccess();
  }, [accessReason]);

  const targetName = model.target?.name ?? "";
  const startFailed = (error: unknown) => {
    const writers = sessionMoveChangedWriters(error);
    if (
      writers.length > 0 ||
      (error instanceof SessionMoveApiError && error.code === "move_writers_changed")
    ) {
      setDraft(previous => ({ ...previous, writers, notice: "changed" }));
      return;
    }
    if (error instanceof SessionMoveApiError && error.code === "release_preview_stale") {
      void preflight.refetch();
    }
  };
  const submit = () => {
    if (!model.target || !model.canSubmit) return;
    const target = model.target;
    run.start.mutate(
      {
        source: { computer: sourceComputer, session_id: source.id },
        target: { computer: target.computerId, profile: "" },
        message: draft.message.trim(),
        add_project: target.clone ? true : undefined,
        release_retained: releaseInput(response, target.computerId),
        confirmed_writers: startWriters.map(writer => writer.id),
        ...(input.requestId ? { request_id: input.requestId } : {}),
        idempotency_key: `web-${createClientId()}`,
      },
      {
        onSuccess: started =>
          setDraft(previous => ({ ...previous, moveId: started.move_id, notice: null })),
        onError: startFailed,
      }
    );
  };
  const confirmWriters = () => {
    if (!moveId || !reviewWriters) return;
    run.confirm.mutate(
      {
        id: moveId,
        body: {
          writers_revision: reviewRevision,
          confirmed_writers: reviewWriters.map(writer => writer.id),
        },
      },
      {
        onSuccess: () => setDraft(previous => ({ ...previous, review: null, notice: null })),
        onError: error => {
          const writers = sessionMoveChangedWriters(error);
          if (writers.length === 0) return;
          const revision = sessionMoveChangedRevision(error) ?? reviewRevision + 1;
          setDraft(previous => ({
            ...previous,
            review: { revision, writers },
            notice: "changed-again",
          }));
        },
      }
    );
  };
  const cancelMove = () => {
    if (!moveId) {
      input.onClose();
      return;
    }
    run.cancel.mutate(moveId, {
      onSuccess: () => {
        void invalidateSessionMoveQueries(
          queryClient,
          { computerId: sourceComputer, sessionId: source.id, workspaceId: source.workspace_id },
          null
        );
        input.onClose();
      },
      onError: error =>
        toast.error(error instanceof Error ? error.message : "Couldn't cancel the move."),
    });
  };
  const retry = () =>
    setDraft(previous => ({ ...EMPTY_DRAFT, choice: previous.choice, message: previous.message }));

  const writerRows =
    phase === "writers-changed"
      ? sessionMoveWriters({
          revision: reviewRevision,
          current: [...(reviewWriters ?? [])],
          confirmed: sourceMove?.writers?.confirmed ?? [],
        })
      : sessionMovePreflightWriters(
          startWriters,
          draft.writers ? preflightWriters.map(writer => writer.id) : null
        );
  const startError = run.start.error;
  const showStartError =
    startError instanceof Error &&
    !(
      startError instanceof SessionMoveApiError &&
      (startError.code === "move_writers_changed" || startError.code === "release_preview_stale")
    );

  return {
    phase,
    loading: preflight.isPending,
    accessReason,
    sessionRefusal:
      response?.refusal && !accessReason ? { message: response.refusal.message } : null,
    preflightError: preflight.error instanceof Error ? preflight.error.message : null,
    source: computers.computer(sourceComputer, response?.source_name),
    targets: rows,
    selectedId,
    select: (computerId: string) => setDraft(previous => ({ ...previous, choice: computerId })),
    model,
    capture: sessionMoveCaptureView(response?.capture),
    writers: writerRows,
    writersNotice: draft.notice,
    releaseStale:
      run.start.error instanceof SessionMoveApiError &&
      run.start.error.code === "release_preview_stale",
    message: draft.message,
    setMessage: (message: string) => setDraft(previous => ({ ...previous, message })),
    progress,
    targetName: run.status.data?.target.computer_name || targetName,
    error: showStartError ? startError.message : (progress?.error ?? null),
    pending: run.start.isPending || run.confirm.isPending || run.cancel.isPending,
    submit,
    confirmWriters,
    cancelMove,
    retry,
  };
}

export type SessionMoveDialogState = ReturnType<typeof useSessionMoveDialog>;
