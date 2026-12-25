import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { createStoreLogic } from "@xstate/store";
import { useSelector, useStore } from "@xstate/store-react";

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
  sessionMoveSessionRefusal,
  sessionMoveStartTarget,
  sessionMoveTargetRows,
} from "../lib/session-move-preflight-view";
import { sessionMoveProgressView } from "../lib/session-move-progress-view";
import {
  invalidateSessionMoveQueries,
  sessionMovePreflightOptions,
} from "../lib/session-move-query-options";
import { sessionMoveWriters, sessionMoveWritersConfirmation } from "../lib/session-move-state";
import type {
  SessionMoveDialogPhase,
  SessionMoveTargetRow,
  SessionMoveWritersNotice,
} from "../lib/session-move-view";
import { hasActivePrompt } from "../lib/session-running";
import type {
  ComputerMoveWriterPayload,
  ComputerMoveWritersPayload,
  SessionPayload,
} from "../types";
import { useSessionMoveComputers } from "./use-session-move-computers";
import { useSessionMoveArrival } from "./use-session-move-arrival";
import { useSessionMoveRun } from "./use-session-move-run";
import { useSessionMoveTargetProfile } from "./use-session-move-target-profile";

export interface UseSessionMoveDialogInput {
  /** Dismissing the dialog stops preview reads while an admitted move still follows arrival. */
  preflightEnabled: boolean;
  source: SessionPayload;
  sourceComputer: ComputerId;
  /** The agent's proposal card this move confirms (S6), and the computer it named. */
  requestId?: string | null;
  preferredTarget?: string | null;
  onClose: () => void;
  openInThisWindow?: (session: SessionPayload) => void;
  /** The move started: a surface that unmounts before it lands hands the follow to its host. */
  onStarted?: (moveId: string) => void;
}

interface DialogDraft {
  choice: string | null;
  message: string;
  moveId: string | null;
  notice: SessionMoveWritersNotice | null;
  /** The fresh list after `409 move_writers_changed` at start. */
  writers: readonly ComputerMoveWriterPayload[] | null;
  /** The review list after a stale confirm: its revision and the list on screen. */
  review: ComputerMoveWritersPayload | null;
}

const EMPTY_DRAFT: DialogDraft = {
  choice: null,
  message: "",
  moveId: null,
  notice: null,
  writers: null,
  review: null,
};

const sessionMoveDialogLogic = createStoreLogic({
  context: (): DialogDraft => ({ ...EMPTY_DRAFT }),
  on: {
    targetPicked: (context, event: { computerId: string }) => ({
      ...context,
      choice: event.computerId,
    }),
    messageChanged: (context, event: { message: string }) => ({
      ...context,
      message: event.message,
    }),
    moveStarted: (context, event: { moveId: string }) => ({
      ...context,
      moveId: event.moveId,
      notice: null,
    }),
    startWritersChanged: (context, event: { writers: readonly ComputerMoveWriterPayload[] }) => ({
      ...context,
      writers: event.writers,
      notice: "changed",
    }),
    writersConfirmed: context => ({ ...context, review: null, notice: null }),
    reviewWritersChanged: (context, event: { review: ComputerMoveWritersPayload }) => ({
      ...context,
      review: event.review,
      notice: "changed-again",
    }),
    retried: ({ choice, message }) => ({ ...EMPTY_DRAFT, choice, message }),
  },
});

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

function pendingWriterReview(
  moveId: string | null,
  move: SessionMoveStatusResponse | SessionPayload["computer_move"],
  refreshed: ComputerMoveWritersPayload | null
): ComputerMoveWritersPayload | null {
  if (move?.move_id !== moveId || move.phase !== "pending") return null;
  const current = move.pending_reason === "writers_changed" ? move.writers : null;
  // A stale confirm can return a newer revision than the last poll.
  if (refreshed && refreshed.revision > (current?.revision ?? 0)) return refreshed;
  return current ?? null;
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
  targetLoading: boolean,
  locale: Locale
) {
  const { source } = input;
  const response = preflight;
  // The controller refuses before it resolves the source. A resolved peer needs its own link.
  const reason = sessionMoveAccessReason(response?.refusal?.code);
  const accessReason = reason === "link" && response?.source_name ? null : reason;
  const read = response ? sessionMoveTargetRows(response, computers.mark, undefined, locale) : [];
  const rows = targetLoading ? read.map(row => loadingRow(row, selectedId)) : read;
  const model = sessionMoveDialogModel(
    {
      targets: rows,
      selectedId,
      ignored: sessionMoveIgnoredFacts(response?.capture, locale),
      turnRunning: hasActivePrompt(source),
      pullRequestLabel: response ? sessionMovePullRequestLabel(response, locale) : null,
      monitorsCancelled: response ? sessionMoveMonitorsCancelled(response) : 0,
      hasLabels: (source.session_labels?.length ?? 0) > 0,
    },
    locale
  );
  const preflightWriters = response?.writers ?? [];
  const startWriters = draft.writers ?? preflightWriters;
  const progress = status ? sessionMoveProgressView(status, locale) : null;
  const review = pendingWriterReview(moveId, status ?? source.computer_move, draft.review);
  let phase: SessionMoveDialogPhase = "choose";
  if (review) phase = "writers-changed";
  else if (moveId && progress?.failed) phase = "failed";
  else if (moveId) phase = "progress";

  const writerRows = review
    ? sessionMoveWriters(review)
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
    review,
    phase,
    writerRows,
  };
}

function moveDialogActions(
  {
    input,
    draft,
    store,
    moveId,
    preflight,
    canStart,
    run,
    view,
    queryClient,
  }: {
    input: UseSessionMoveDialogInput;
    draft: DialogDraft;
    store: ReturnType<typeof sessionMoveDialogLogic.createStore>;
    moveId: string | null;
    /** The preflight on screen. `refetch` rereads every read that feeds it. */
    preflight: { data: SessionMovePreflightResponse | undefined; refetch: () => unknown };
    /** The start request may use `preflight.data` now (C3, a stale release preview). */
    canStart: boolean;
    run: ReturnType<typeof useSessionMoveRun>;
    view: ReturnType<typeof moveDialogModel>;
    queryClient: ReturnType<typeof useQueryClient>;
  },
  locale: Locale
) {
  const { source, sourceComputer } = input;
  const { model, startWriters, review } = view;
  const startFailed = (error: unknown) => {
    const writers = sessionMoveChangedWriters(error);
    if (
      writers.length > 0 ||
      (error instanceof SessionMoveApiError && error.code === "move_writers_changed")
    ) {
      store.trigger.startWritersChanged({ writers });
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
        onSuccess: started => {
          store.trigger.moveStarted({ moveId: started.move_id });
          input.onStarted?.(started.move_id);
        },
        onError: startFailed,
      }
    );
  };
  const confirmWriters = () => {
    if (!moveId || !review) return;
    run.confirm.mutate(
      {
        id: moveId,
        body: sessionMoveWritersConfirmation(review),
      },
      {
        onSuccess: () => store.trigger.writersConfirmed(),
        onError: error => {
          const writers = sessionMoveChangedWriters(error);
          if (writers.length === 0) return;
          const revision = sessionMoveChangedRevision(error) ?? review.revision + 1;
          store.trigger.reviewWritersChanged({
            review: { revision, current: [...writers], confirmed: review.confirmed },
          });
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
        toast.error(
          error instanceof Error
            ? error.message
            : m.session_actions_couldnt_cancel_the_move({}, { locale })
        ),
    });
  };
  return { submit, confirmWriters, cancelMove, retry: () => store.trigger.retried() };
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
  const { progress } = view;
  const accessReason = preflightError ? null : view.accessReason;
  const startError = startErrorView(run.start.error);
  return {
    accessReason,
    sessionRefusal: preflightError || accessReason ? null : sessionMoveSessionRefusal(response),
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
  const locale = useLocale();

  const { source, sourceComputer } = input;
  const queryClient = useQueryClient();
  const store = useStore(sessionMoveDialogLogic);
  const draft = useSelector(store, snapshot => snapshot.context);
  const computers = useSessionMoveComputers();
  const preflight = useQuery(
    sessionMovePreflightOptions(sourceComputer, source.id, input.preflightEnabled)
  );
  const moveId = draft.moveId ?? openSourceMoveId(source);
  const run = useSessionMoveRun(moveId);

  const status = run.status.data;
  const baseRows = preflight.data
    ? sessionMoveTargetRows(preflight.data, computers.mark, undefined, locale)
    : [];
  const chosenId =
    draft.choice ?? sessionMoveInitialTarget(baseRows, input.preferredTarget ?? null);
  const profile = useSessionMoveTargetProfile({
    enabled: input.preflightEnabled,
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
    profile.pending,
    locale
  );
  useSessionMoveArrival(input, moveId);
  // W11: after a stale release preview, confirm waits until the fresh files and digest render.
  const canStart =
    profile.ready &&
    !response?.refusal &&
    !profile.error &&
    !preflight.isFetching &&
    !preflight.isError;
  const refreshPreflight = () =>
    Promise.all([
      preflight.refetch({ cancelRefetch: false }),
      profile.refetch({ cancelRefetch: false }),
    ]);
  const actions = moveDialogActions(
    {
      input,
      draft,
      store,
      moveId,
      preflight: {
        data: response,
        refetch: () => Promise.all([preflight.refetch(), profile.refetch()]),
      },
      canStart,
      run,
      view,
      queryClient,
    },
    locale
  );
  return {
    phase: view.phase,
    loading: preflight.isPending,
    refreshPreflight,
    isPreflightFetching: preflight.isFetching || profile.fetching,
    preflightUpdatedAt: preflight.dataUpdatedAt,
    retryPreflight:
      preflight.isError || response?.refusal || profile.error
        ? () => void refreshPreflight()
        : undefined,
    ...moveDialogFeedback(view, response, status, preflight.error, profile.error, run),
    source: computers.computer(sourceComputer, response?.source_name),
    targets: view.rows,
    selectedId: view.selectedId,
    select: (computerId: string) => store.trigger.targetPicked({ computerId }),
    /** `canSubmit` also waits for the chosen profile's read and a release preview reread. */
    model: { ...view.model, canSubmit: view.model.canSubmit && canStart },
    /** The chosen profile's preflight reads: the target row shows as loading. */
    targetLoading: profile.pending,
    /** The target profile line (C3): the target's profiles, the reviewed one selected. */
    profile: profile.choice,
    capture: sessionMoveCaptureView(response?.capture, locale),
    writers: view.writerRows,
    writersNotice: draft.notice,
    message: draft.message,
    setMessage: (message: string) => store.trigger.messageChanged({ message }),
    ...actions,
  };
}

export type SessionMoveDialogState = ReturnType<typeof useSessionMoveDialog>;
