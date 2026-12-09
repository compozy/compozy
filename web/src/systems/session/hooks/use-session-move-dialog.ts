import { useEffect, useEffectEvent, useState, type Dispatch, type SetStateAction } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";
import type { ComputerId } from "@/lib/computer-scope";
import { createClientId } from "@/lib/client-id";

import {
  SessionMoveApiError,
  sessionMoveChangedRevision,
  sessionMoveChangedWriters,
  type SessionMovePreflightResponse,
  type SessionMoveStatusResponse,
} from "../adapters/session-move-api";
import { sessionMoveDialogModel, sessionMoveInitialTarget } from "../lib/session-move-dialog-model";
import {
  preflightReleasePreview,
  sessionMoveAccessReason,
  sessionMoveCaptureView,
  sessionMoveIgnoredFacts,
  sessionMoveMonitorsCancelled,
  sessionMovePreflightWriters,
  sessionMovePullRequestLabel,
  sessionMoveStartTarget,
  sessionMoveTargetRows,
} from "../lib/session-move-preflight-view";
import { sessionMoveProgressView } from "../lib/session-move-progress-view";
import {
  invalidateSessionMoveQueries,
  sessionMovePreflightOptions,
  subscribeSessionMoveArrival,
} from "../lib/session-move-query-options";
import { sessionMoveWriters } from "../lib/session-move-state";
import type {
  SessionMoveDialogPhase,
  SessionMoveTargetRow,
  SessionMoveWritersNotice,
} from "../lib/session-move-view";
import { hasActivePrompt } from "../lib/session-running";
import type { ComputerMoveWriterPayload, SessionPayload } from "../types";
import { useSessionMoveComputers } from "./use-session-move-computers";
import { useSessionMoveRetarget } from "./use-session-move-retarget";
import { useSessionMoveRun } from "./use-session-move-run";
import { useSessionMoveTargetProfile } from "./use-session-move-target-profile";

export interface UseSessionMoveDialogInput {
  source: SessionPayload;
  sourceComputer: ComputerId;
  /** The agent's proposal card this move confirms (S6), and the computer it named. */
  requestId?: string | null;
  preferredTarget?: string | null;
  onClose: () => void;
  openInThisWindow?: (session: SessionPayload) => void;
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
    ? { worktree_id: preview.worktree_id, preview_digest: preview.preview_digest }
    : null;
}

/** The chosen row while its profile's preflight reads: name and status only. */
function loadingRow(row: SessionMoveTargetRow, selectedId: string | null): SessionMoveTargetRow {
  if (row.computerId !== selectedId) return row;
  return {
    ...row,
    clone: null,
    derivedBranch: null,
    runtimeFallback: null,
    releaseHold: null,
    defaultProfile: null,
  };
}

function moveDialogModel(
  input: UseSessionMoveDialogInput,
  draft: DialogDraft,
  computers: ReturnType<typeof useSessionMoveComputers>,
  preflight: SessionMovePreflightResponse | undefined,
  moveId: string | null,
  status: SessionMoveStatusResponse | undefined,
  selectedId: string | null,
  /** The chosen profile's preflight reads: the chosen row shows none of the old profile's facts. */
  targetLoading: boolean
) {
  const { source } = input;
  const response = preflight;
  const accessReason = sessionMoveAccessReason(response?.refusal?.code);
  const read = response ? sessionMoveTargetRows(response, computers.mark) : [];
  const rows = targetLoading ? read.map(row => loadingRow(row, selectedId)) : read;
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
  const progress = status ? sessionMoveProgressView(status) : null;
  const sourceMove = source.computer_move;
  const reviewWriters =
    draft.review?.writers ??
    (sourceMove?.move_id === moveId && sourceMove?.pending_reason === "writers_changed"
      ? (sourceMove.writers?.current ?? null)
      : null);
  const reviewRevision = draft.review?.revision ?? sourceMove?.writers?.revision ?? 0;
  const statusPending = status?.phase === "pending" || status === undefined;
  let phase: SessionMoveDialogPhase = "choose";
  if (moveId && reviewWriters && statusPending) phase = "writers-changed";
  else if (moveId && progress?.failed) phase = "failed";
  else if (moveId) phase = "progress";

  const writerRows =
    phase === "writers-changed" && reviewWriters
      ? sessionMoveWriters({
          revision: reviewRevision,
          current: [...reviewWriters],
          confirmed: sourceMove?.writers?.confirmed ?? [],
        })
      : sessionMovePreflightWriters(
          startWriters,
          draft.writers ? preflightWriters.map(writer => writer.id) : null
        );
  return {
    accessReason,
    rows,
    selectedId,
    model,
    startWriters,
    progress,
    reviewWriters,
    reviewRevision,
    phase,
    writerRows,
  };
}

function useMoveArrival(
  input: UseSessionMoveDialogInput,
  moveId: string | null,
  scopeComputer: (id: string) => ComputerId,
  queryClient: ReturnType<typeof useQueryClient>
) {
  const retarget = useSessionMoveRetarget(input.openInThisWindow);
  const followMovedSession = useEffectEvent((move: SessionMoveStatusResponse) => {
    const target = {
      computerId: scopeComputer(move.target.computer_id),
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

function moveDialogActions({
  input,
  draft,
  setDraft,
  moveId,
  preflight,
  canStart,
  run,
  view,
  queryClient,
}: {
  input: UseSessionMoveDialogInput;
  draft: DialogDraft;
  setDraft: Dispatch<SetStateAction<DialogDraft>>;
  moveId: string | null;
  /** The preflight on screen. `refetch` rereads every read that feeds it. */
  preflight: { data: SessionMovePreflightResponse | undefined; refetch: () => unknown };
  /** The start request may use `preflight.data` now (C3, a stale release preview). */
  canStart: boolean;
  run: ReturnType<typeof useSessionMoveRun>;
  view: ReturnType<typeof moveDialogModel>;
  queryClient: ReturnType<typeof useQueryClient>;
}) {
  const { source, sourceComputer } = input;
  const { model, startWriters, reviewWriters, reviewRevision } = view;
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
    if (!model.target || !model.canSubmit || !canStart) return;
    const target = model.target;
    run.start.mutate(
      {
        source: { computer: sourceComputer, session_id: source.id },
        // C3: the profile the reviewed preflight resolved, never an empty one it named.
        target: sessionMoveStartTarget(preflight.data, target.computerId),
        message: draft.message.trim(),
        add_project: target.clone ? true : undefined,
        // W8: only the hold that both surfaces render with its files ("Release and move").
        release_retained: model.releaseHold
          ? releaseInput(preflight.data, target.computerId)
          : null,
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

  return { submit, confirmWriters, cancelMove, retry };
}

function startErrorView(startError: unknown) {
  const code = startError instanceof SessionMoveApiError ? startError.code : null;
  return {
    releaseStale: code === "release_preview_stale",
    message:
      startError instanceof Error &&
      code !== "move_writers_changed" &&
      code !== "release_preview_stale"
        ? startError.message
        : null,
  };
}

function moveDialogFeedback(
  view: ReturnType<typeof moveDialogModel>,
  response: SessionMovePreflightResponse | undefined,
  status: SessionMoveStatusResponse | undefined,
  preflightError: unknown,
  profileError: string | null,
  run: ReturnType<typeof useSessionMoveRun>
) {
  const { accessReason, progress } = view;
  const startError = startErrorView(run.start.error);
  return {
    accessReason,
    sessionRefusal: accessReason ? null : (response?.refusal ?? null),
    preflightError: preflightError instanceof Error ? preflightError.message : profileError,
    releaseStale: startError.releaseStale,
    progress,
    targetName: status?.target.computer_name || view.model.target?.name || "",
    error: startError.message ?? progress?.error ?? null,
    pending: run.start.isPending || run.confirm.isPending || run.cancel.isPending,
  };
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

  const status = run.status.data;
  const baseRows = preflight.data ? sessionMoveTargetRows(preflight.data, computers.mark) : [];
  const chosenId =
    draft.choice ?? sessionMoveInitialTarget(baseRows, input.preferredTarget ?? null);
  const profile = useSessionMoveTargetProfile({
    sourceComputer,
    sessionId: source.id,
    preflight: preflight.data,
    targetId: chosenId,
    scope: computers.scope,
  });
  const response = profile.response;
  const view = moveDialogModel(
    input,
    draft,
    computers,
    response,
    moveId,
    status,
    chosenId,
    profile.pending
  );
  useMoveArrival(input, moveId, computers.scope, queryClient);
  // W11: after a stale release preview, confirm waits until the fresh files and digest render.
  const canStart = profile.ready && !preflight.isFetching;
  const actions = moveDialogActions({
    input,
    draft,
    setDraft,
    moveId,
    preflight: {
      data: response,
      refetch: () => Promise.all([preflight.refetch(), profile.refetch()]),
    },
    canStart,
    run,
    view,
    queryClient,
  });
  return {
    phase: view.phase,
    loading: preflight.isPending,
    ...moveDialogFeedback(view, response, status, preflight.error, profile.error, run),
    source: computers.computer(sourceComputer, response?.source_name),
    targets: view.rows,
    selectedId: view.selectedId,
    select: (computerId: string) => setDraft(previous => ({ ...previous, choice: computerId })),
    /** `canSubmit` also waits for the chosen profile's read and a release preview reread. */
    model: { ...view.model, canSubmit: view.model.canSubmit && canStart },
    /** The chosen profile's preflight reads: the target row shows as loading. */
    targetLoading: profile.pending,
    /** The target profile line (C3): the target's profiles, the reviewed one selected. */
    profile: profile.choice,
    capture: sessionMoveCaptureView(response?.capture),
    writers: view.writerRows,
    writersNotice: draft.notice,
    message: draft.message,
    setMessage: (message: string) => setDraft(previous => ({ ...previous, message })),
    ...actions,
  };
}

export type SessionMoveDialogState = ReturnType<typeof useSessionMoveDialog>;
