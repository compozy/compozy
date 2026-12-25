import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import {
  moveSessionToLater,
  resumeSessionFromLater,
  type MoveSessionToLaterRequest,
} from "../adapters/session-later-api";
import { batchSkipNote, batchVerbPast, reportBatch } from "../lib/session-batch-feedback";
import { batchSkipReason, type BatchVerb } from "../lib/session-batch-eligibility";
import {
  runningSessionIds,
  runSessionBatch,
  sessionBatchFailureMessage,
} from "../lib/session-batch";
import { sessionComputerOf, sessionOwnerKeyFor, sessionRowKeyFor } from "../lib/session-row-ref";
import type { SessionBatchAdmission } from "./use-session-batch-admission";
import { settleSessionDeparture } from "../lib/session-departure-settle";
import { startSessionDeparture } from "../stores/session-departures-store";
import type { SessionPayload } from "../types";
import { requireWorkspace } from "./session-action-workspace";
import { useAbortableMutationRequest } from "./use-abortable-mutation-request";
import type { SessionActionTarget } from "./use-session-actions";
import type { SessionRowWork } from "./use-session-row-work";
import { useSessionTitleOf } from "./use-session-display-title";

type LaterVerb = Extract<BatchVerb, "later" | "back-from-later">;

/** A captured session without a project belongs to User, unlike an absent UI selection. */
function ownerWorkspace(workspaceId: string | null | undefined, locale: Locale): string {
  return requireWorkspace(workspaceId ?? "", locale);
}

/** The Move to Later dialog a host renders with `DeferredSessionLaterDialog`. */
export interface SessionLaterConfirmation {
  open: boolean;
  /** The sessions the dialog moves; more than one is a bulk move. */
  sessions: readonly SessionPayload[];
  isMoving: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: (request: MoveSessionToLaterRequest) => void;
}

function reportError(action: LaterVerb, error: unknown, locale: Locale): void {
  toast.error(
    error instanceof Error && error.message
      ? error.message
      : sessionBatchFailureMessage(action, locale)
  );
}

/** Splits a selection into the sessions a verb applies to and the skipped ones by reason. */
function eligibleFor(
  action: LaterVerb,
  sessions: readonly SessionPayload[],
  alsoSkipped: ReadonlyMap<string, number> = new Map(),
  locale: Locale
) {
  const eligible: SessionPayload[] = [];
  const skipped = new Map(alsoSkipped);
  for (const session of sessions) {
    const reason = batchSkipReason(action, session, locale);
    if (reason === null) eligible.push(session);
    else skipped.set(reason, (skipped.get(reason) ?? 0) + 1);
  }
  if (eligible.length === 0) {
    const note = batchSkipNote(skipped, locale);
    if (note)
      toast.info(
        m.session_actions_no_sessions_value(
          { value: batchVerbPast(action, undefined, locale) },
          { locale }
        ),
        {
          description: note,
        }
      );
  }
  return { eligible, skipped };
}

/** Parks the supplied row in Later; the daemon stops its whole tree first. */
export function useMoveSessionToLater() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const request = useAbortableMutationRequest();
  return useMutation({
    mutationFn: ({
      id,
      workspace_id,
      profile_name,
      body,
      computerId,
    }: SessionActionTarget & { body: MoveSessionToLaterRequest }) =>
      request(signal =>
        isRemoteComputerId(computerId)
          ? moveSessionToLater(
              ownerWorkspace(workspace_id, locale),
              id,
              profile_name,
              body,
              signal,
              computerId
            )
          : moveSessionToLater(ownerWorkspace(workspace_id, locale), id, profile_name, body, signal)
      ),
    onMutate: ({ id, computerId }) => startSessionDeparture("later", [{ id }], computerId),
    onSettled: (_data, error, { id, workspace_id, computerId }, release) =>
      settleSessionDeparture(
        queryClient,
        { workspaceId: ownerWorkspace(workspace_id, locale), sessionIds: [id], computerId },
        error,
        release
      ),
  });
}

/** Brings the supplied row back from Later and refreshes the catalogs that list it. */
export function useResumeSessionFromLater() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const request = useAbortableMutationRequest();
  return useMutation({
    mutationFn: ({ id, workspace_id, profile_name, computerId }: SessionActionTarget) =>
      request(signal =>
        isRemoteComputerId(computerId)
          ? resumeSessionFromLater(
              ownerWorkspace(workspace_id, locale),
              id,
              profile_name,
              {},
              signal,
              computerId
            )
          : resumeSessionFromLater(
              ownerWorkspace(workspace_id, locale),
              id,
              profile_name,
              {},
              signal
            )
      ),
    onMutate: ({ id, computerId }) =>
      startSessionDeparture("back-from-later", [{ id }], computerId),
    onSettled: (_data, error, { id, workspace_id, computerId }, release) =>
      settleSessionDeparture(
        queryClient,
        { workspaceId: ownerWorkspace(workspace_id, locale), sessionIds: [id], computerId },
        error,
        release
      ),
  });
}

/**
 * Move to Later and Back from Later for a session list host, single and bulk.
 * Move to Later always asks first (an optional reason and return date); Back
 * from Later runs at once. Batches run with bounded concurrency through `runSessionBatch`
 * and report once, as archive does. `busy` is the host's other lifecycle work:
 * while it runs, these verbs decline, and the host folds `pendingAction` back
 * into its own lock. A single Back from Later is work of its row in `rowWork`.
 * `batchRunning` is the host's one synchronous batch admission, so a Later batch
 * and any sibling batch family cannot both start in one turn.
 */
export function useSessionLaterActions({
  busy,
  batchRunning,
  rowWork,
  onMovedToLater,
  computerOf,
  computerNameOf,
}: {
  busy: boolean;
  batchRunning: SessionBatchAdmission;
  /** The host's single actions: Back from Later locks only its own row. */
  rowWork: SessionRowWork;
  /** Each session this host moved to Later, single or batched, once the daemon confirmed it. */
  onMovedToLater?: (session: SessionPayload) => void;
  computerOf?: (session: SessionPayload) => ComputerId | undefined;
  computerNameOf?: (computerId: ComputerId) => string | undefined;
}) {
  const locale = useLocale();

  const move = useMoveSessionToLater();
  const titleOf = useSessionTitleOf();
  const back = useResumeSessionFromLater();
  const withComputer = (session: SessionPayload) => {
    const targetComputer = computerOf?.(session) ?? sessionComputerOf(session);
    return isRemoteComputerId(targetComputer)
      ? { ...session, computerId: targetComputer }
      : session;
  };
  const [target, setTarget] = useState<{
    sessions: readonly SessionPayload[];
    skipped: ReadonlyMap<string, number>;
  } | null>(null);
  const [batch, setBatch] = useState<{ action: LaterVerb; runningIds: readonly string[] } | null>(
    null
  );

  const pendingAction: LaterVerb | null = batch?.action ?? (move.isPending ? "later" : null);
  const pendingSessionIds: readonly string[] =
    batch !== null
      ? batch.runningIds
      : move.isPending && move.variables
        ? [sessionOwnerKeyFor(move.variables)]
        : [];
  const locked = () => busy || pendingAction !== null || batchRunning.held();

  const runBatch = (
    action: LaterVerb,
    sessions: readonly SessionPayload[],
    skipped: ReadonlyMap<string, number>,
    execute: (session: SessionPayload) => Promise<unknown>
  ) => {
    if (batchRunning.held()) return Promise.resolve(null);
    batchRunning.hold();
    setBatch({ action, runningIds: [] });
    const byId = new Map(sessions.map(session => [sessionRowKeyFor(session), session]));
    return runSessionBatch({
      action,
      ids: sessions.map(session => sessionRowKeyFor(session)),
      previous: [],
      sessions,
      execute: rowKey => execute(byId.get(rowKey)!),
      onProgress: results => setBatch({ action, runningIds: runningSessionIds(results) }),
    })
      .then(results => {
        reportBatch(action, results, sessions, skipped, computerNameOf, titleOf, locale);
        return results;
      })
      .finally(() => {
        batchRunning.release();
        setBatch(null);
      });
  };

  const confirmMove = (body: MoveSessionToLaterRequest) => {
    if (!target || move.isPending || batchRunning.held()) return;
    const { sessions, skipped } = target;
    if (sessions.length === 1 && skipped.size === 0) {
      const session = sessions[0]!;
      move.mutate(
        { ...withComputer(session), body },
        {
          onError: error => reportError("later", error, locale),
          onSuccess: () => {
            setTarget(null);
            onMovedToLater?.(session);
          },
        }
      );
      return;
    }
    void runBatch("later", sessions, skipped, async session => {
      await move.mutateAsync({ ...withComputer(session), body });
      onMovedToLater?.(session);
    }).then(results => {
      // A partial failure keeps the dialog open on the sessions still to move,
      // with the same reason and date, so a retry does not retype the form.
      const failedKeys = new Set(
        (results ?? []).flatMap(result => (result.status === "failed" ? [result.id] : []))
      );
      const failed = sessions.filter(session => failedKeys.has(sessionRowKeyFor(session)));
      setTarget(failed.length > 0 ? { sessions: failed, skipped: new Map() } : null);
    });
  };

  return {
    pendingAction,
    pendingSessionIds,
    handlers: {
      onMoveToLater: (session: SessionPayload) => {
        if (!locked() && !rowWork.held(session))
          setTarget({ sessions: [session], skipped: new Map() });
      },
      onMoveToLaterMany: (
        sessions: readonly SessionPayload[],
        alsoSkipped?: ReadonlyMap<string, number>
      ) => {
        if (locked()) return;
        const { eligible, skipped } = eligibleFor("later", sessions, alsoSkipped, locale);
        if (eligible.length > 0) setTarget({ sessions: eligible, skipped });
      },
      onBackFromLater: (session: SessionPayload) => {
        if (!locked())
          rowWork.run(
            session,
            () => back.mutateAsync(withComputer(session)),
            error => reportError("back-from-later", error, locale)
          );
      },
      onBackFromLaterMany: (sessions: readonly SessionPayload[]) => {
        if (locked()) return;
        const { eligible, skipped } = eligibleFor("back-from-later", sessions, undefined, locale);
        if (eligible.length > 0) {
          void runBatch("back-from-later", eligible, skipped, session =>
            back.mutateAsync(withComputer(session))
          );
        }
      },
    },
    laterDialog: {
      open: target !== null,
      sessions: target?.sessions ?? [],
      isMoving: move.isPending || batch?.action === "later",
      onOpenChange: open => {
        if (!open && !move.isPending && !batchRunning.held()) setTarget(null);
      },
      onConfirm: confirmMove,
    } satisfies SessionLaterConfirmation,
  };
}
