import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useSessionBatchMenuActions } from "@/systems/session/hooks/use-session-batch-menu-actions";
import { batchSkipNote, batchVerbPast, reportBatch } from "../lib/session-batch-feedback";
import { splitBatchTargets } from "../lib/session-batch-eligibility";
import { useQueryClient } from "@tanstack/react-query";

import { useRef, useState } from "react";
import { toast } from "@compozy/ui";

import {
  lifecyclePendingSessionIds,
  runSessionBatch,
  type SessionBatchResult,
} from "../lib/session-batch";
import { sessionRowKeyFor } from "../lib/session-row-ref";

import {
  sessionBatchCoverage,
  sessionTreeBatchOrder,
  type SessionTrees,
} from "../lib/session-tree";
import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import type { SessionPayload } from "../types";
import {
  useArchiveSession,
  useDeleteSession,
  useStopSession,
  useUnarchiveSession,
} from "./use-session-actions";
import { confirmSessionDelete } from "./session-delete-confirmation";
import { useSessionDeleteTarget } from "./use-session-delete-target";
import {
  archiveTarget,
  lifecycleComputerScope,
  notifyArchivedSessions,
  descendantsOf,
  reportActionError,
  reportDeletedSessions,
  settleTreeTarget,
} from "@/systems/session/hooks/session-lifecycle-helpers";
import { useSessionLaterActions } from "./use-session-later-actions";
import { useSessionBatchAdmission } from "./use-session-batch-admission";
import { useMarkSessionSeenAction } from "./use-mark-session-seen";
import { useSessionProcessChoice } from "./use-session-process-choice";
import { useSessionRenameDialog } from "./use-session-rename-dialog";
import { useSessionArchiveUndo } from "./use-session-archive-undo";
import { useSessionRowWork } from "./use-session-row-work";
import { useSessionDeleteSubagents } from "./use-session-delete-subagents";
import type { SubagentSelectionEntry } from "../lib/subagent-selection";
import type {
  SessionBatchExtras,
  SessionLifecycleOptions,
  SessionLifecycleAction,
  UseSessionLifecycleActionsResult,
} from "./session-lifecycle-types";

export type {
  SessionDeleteConfirmation,
  SessionLifecycleAction,
  SessionLifecycleActionHandlers,
  SessionProcessChoiceConfirmation,
  SessionRenameConfirmation,
  UseSessionLifecycleActionsResult,
} from "./session-lifecycle-types";
import { useSessionTitleOf } from "./use-session-display-title";

const NO_READ_ERRORS: ReadonlyMap<string, unknown> = new Map();

/**
 * Owns the mutation and confirmation state behind session-list lifecycle menus.
 * Lists stay presentational and their host keeps one shared delete confirmation.
 */
export function useSessionLifecycleActions(
  options: SessionLifecycleOptions = {}
): UseSessionLifecycleActionsResult {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const titleOf = useSessionTitleOf();
  const windowComputerId = useCurrentComputerId();
  const {
    archiveRequestOwnerId,
    onArchiveSuccess,
    onLaterSuccess,
    computerOf,
    computerNameOf,
    ...deleteOptions
  } = options;
  const { rowComputerId, withComputer } = lifecycleComputerScope(computerOf);
  const stop = useStopSession();
  const archive = useArchiveSession({ requestOwnerId: archiveRequestOwnerId });
  const unarchive = useUnarchiveSession();
  const remove = useDeleteSession(deleteOptions);
  const rename = useSessionRenameDialog(withComputer);
  const deleteConfirmationState = useSessionDeleteTarget(queryClient, windowComputerId);
  const {
    target: deleteTarget,
    setTarget: setDeleteTarget,
    childrenPending,
    childSessions,
    includedTrees: includedDeleteTrees,
    prepare: prepareDeleteTarget,
    cancelPrepare: cancelDeletePrepare,
    close: closeDeleteTarget,
    narrowToRemaining: narrowDeleteTarget,
  } = deleteConfirmationState;
  const [batchAction, setBatchAction] = useState<SessionLifecycleAction | null>(null);
  const [batchResults, setBatchResults] = useState<readonly SessionBatchResult[]>([]);
  const batchRunning = useSessionBatchAdmission();
  const deleteConfirmation = useRef(0);
  // The current fresh-detail read; close releases it without letting a stale finally clear a new one.
  const deleteConfirmRequest = useRef<number | null>(null);
  const deleteSession = deleteTarget?.sessions[0] ?? null;
  const subagentDeletes = useSessionDeleteSubagents();
  // The answer a delete got, so a retry of its failures repeats it.
  const deletePolicy = useRef<SessionProcessPolicy | undefined>(undefined);

  const rowWork = useSessionRowWork();

  // Rename and delete keep their dialog open, so the complete host waits for them. A single stop,
  // archive or unarchive is work of its own row.
  const dialogPending = rename.pending ? "rename" : remove.isPending ? "delete" : null;
  const ownPending = batchAction ?? dialogPending;
  const later = useSessionLaterActions({
    busy: ownPending !== null,
    batchRunning,
    rowWork,
    onMovedToLater: onLaterSuccess,
    computerOf: rowComputerId,
    computerNameOf,
  });
  const markSeen = useMarkSessionSeenAction(rowComputerId);
  const archiveUndo = useSessionArchiveUndo(computerNameOf);
  const menuBatch = useSessionBatchMenuActions(
    ownPending !== null || later.pendingAction !== null,
    batchRunning,
    setBatchAction,
    setBatchResults,
    rowComputerId,
    computerNameOf
  );
  const pendingAction = ownPending ?? later.pendingAction;
  const hostSessionIds = lifecyclePendingSessionIds({
    batching: batchAction !== null,
    batchResults,
    ownPending: ownPending !== null,
    mutationSessionId:
      rename.pendingKey ??
      (remove.isPending && remove.variables ? sessionRowKeyFor(remove.variables) : undefined),
    laterSessionIds: later.pendingSessionIds,
  });

  const { askAboutProcesses, processDialog, checkingIds } = useSessionProcessChoice({
    queryClient,
    pendingAction,
    batchRunning,
    cancelDeletePrepare,
  });

  const notifyArchived = (session: SessionPayload, trees?: SessionTrees) =>
    notifyArchivedSessions(queryClient, session, trees, onArchiveSuccess);
  /** One action on one row: the other rows stay free, and a failure is reported. */
  const runOnRow = (
    action: "stop" | "archive" | "unarchive",
    session: SessionPayload,
    work: () => Promise<unknown>
  ) => rowWork.run(session, work, error => reportActionError(action, error, locale));
  const askForRow = (
    action: "stop" | "archive",
    session: SessionPayload,
    run: Parameters<typeof askAboutProcesses>[2]
  ) => {
    if (!rowWork.held(session)) askAboutProcesses(action, [session], run);
  };

  /** Lock lifecycle controls until the bounded batch has settled every target. */
  const runBatch = async (
    action: "stop" | "archive" | "unarchive" | "delete",
    sessions: readonly SessionPayload[],
    previous: readonly SessionBatchResult[] = [],
    processes?: SessionProcessPolicy,
    readErrors: ReadonlyMap<string, unknown> = NO_READ_ERRORS,
    trees?: SessionTrees
  ): Promise<SessionBatchResult[] | null> => {
    const policy = processes ? { processes } : {};
    if (batchRunning.held() || pendingAction !== null || sessions.length === 0) return null;
    cancelDeletePrepare();
    batchRunning.hold();
    setBatchAction(action);
    const coveredBy = sessionBatchCoverage(action, sessions, trees);
    const byKey = new Map(sessions.map(session => [sessionRowKeyFor(session), session]));
    return runSessionBatch({
      action,
      ids: sessionTreeBatchOrder(sessions, coveredBy).map(session => sessionRowKeyFor(session)),
      previous,
      sessions,
      coveredBy,
      onProgress: setBatchResults,
      execute: async rowKey => {
        const session = byKey.get(rowKey)!;
        if (action === "delete" || action === "archive") {
          await settleTreeTarget(action, coveredBy.has(rowKey), async () => {
            if (readErrors.has(rowKey)) throw readErrors.get(rowKey);
            if (action === "delete")
              await remove.mutateAsync({
                ...withComputer(session),
                ...policy,
                ...descendantsOf(session, trees),
              });
            else {
              await archive.mutateAsync(archiveTarget(withComputer(session), processes, trees));
              await notifyArchived(session, trees);
            }
          });
          return;
        }
        if (readErrors.has(rowKey)) throw readErrors.get(rowKey);
        if (action === "unarchive") await unarchive.mutateAsync(withComputer(session));
        else {
          const outcome = await stop.mutateAsync({
            ...withComputer(session),
            wait: true,
            ...policy,
          });
          if (!outcome.verified || outcome.state !== "stopped") {
            throw new Error(
              outcome.attention ||
                m.session_actions_session_stop_could_not_be_verified({}, { locale })
            );
          }
        }
      },
    }).finally(() => {
      batchRunning.release();
      setBatchAction(null);
    });
  };

  const actOnMany = (
    action: "stop" | "archive" | "unarchive",
    sessions: readonly SessionPayload[],
    { onSettled, skipped: alsoSkipped }: SessionBatchExtras = {}
  ) => {
    const { eligible, skipped } = splitBatchTargets(action, sessions, alsoSkipped, locale);
    if (eligible.length === 0) {
      onSettled?.([]);
      const skipNote = batchSkipNote(skipped, locale);
      if (skipNote)
        toast.info(
          m.session_actions_no_sessions_value(
            { value: batchVerbPast(action, undefined, locale) },
            { locale }
          ),
          { description: skipNote }
        );
      return;
    }
    const run = (
      processes?: SessionProcessPolicy,
      readErrors?: ReadonlyMap<string, unknown>,
      trees?: SessionTrees
    ) => {
      void runBatch(action, eligible, [], processes, readErrors, trees).then(results => {
        if (!results) return;
        const undo =
          action === "archive"
            ? archiveUndo.forBatch(results, eligible.map(withComputer), trees)
            : undefined;
        reportBatch(action, results, eligible, skipped, computerNameOf, titleOf, locale, undo);
        onSettled?.(results);
      });
    };
    if (action === "unarchive") run();
    else askAboutProcesses(action, eligible, run);
  };

  /** Retry failed IDs while preserving successful results across the dialog lifetime. */
  const confirmDeleteMany = async (
    readErrors?: ReadonlyMap<string, unknown>,
    trees?: SessionTrees,
    refreshedSessions?: ReadonlyMap<string, SessionPayload>
  ) => {
    if (!deleteTarget?.open || childrenPending) return;
    const failedIds = new Set(
      batchResults.flatMap(result => (result.status === "failed" ? [result.id] : []))
    );
    const targets =
      failedIds.size > 0
        ? deleteTarget.sessions.filter(session => failedIds.has(sessionRowKeyFor(session)))
        : deleteTarget.sessions;
    // The selection's subagents delete through their own route, each before its parent.
    const settled = await subagentDeletes.aroundSessions(trees, deletePolicy.current, withheld => {
      const errors = new Map([...(readErrors ?? []), ...withheld]);
      return runBatch("delete", targets, batchResults, deletePolicy.current, errors, trees);
    });
    if (!settled) return;
    const { results, subagentResults } = settled;
    const doneKeys = new Set(
      results.flatMap(result => (result.status === "done" ? [result.id] : []))
    );
    const failures = [...results, ...subagentResults].filter(result => result.status === "failed");
    deleteTarget.onSelectionChange?.(failures.map(result => result.id));
    if (failures.length === 0) {
      setDeleteTarget(target => (target ? { ...target, open: false } : null));
      reportDeletedSessions(results, subagentResults, locale);
    } else
      narrowDeleteTarget(
        deleteTarget.sessions.flatMap(session => {
          const key = sessionRowKeyFor(session);
          return doneKeys.has(key) ? [] : [refreshedSessions?.get(key) ?? session];
        })
      );
  };

  /** Keep single-row deletion behavior while routing selection batches through result tracking. */
  const performDelete = (
    processes?: SessionProcessPolicy,
    readErrors?: ReadonlyMap<string, unknown>,
    trees?: SessionTrees,
    refreshedSessions?: ReadonlyMap<string, SessionPayload>
  ) => {
    if (!deleteTarget?.open || !deleteSession || remove.isPending || batchRunning.held()) return;
    if (processes) deletePolicy.current = processes;
    if (deleteTarget?.bulk) {
      void confirmDeleteMany(readErrors, trees, refreshedSessions);
      return;
    }
    const deleteKey = sessionRowKeyFor(deleteSession);
    const policy = deletePolicy.current ? { processes: deletePolicy.current } : {};
    remove.mutate(
      { ...withComputer(deleteSession), ...policy, ...descendantsOf(deleteSession, trees) },
      {
        onError: error => reportActionError("delete", error, locale),
        onSuccess: () => {
          setDeleteTarget(current =>
            current?.sessions[0] && sessionRowKeyFor(current.sessions[0]) === deleteKey
              ? { ...current, open: false }
              : current
          );
        },
      }
    );
  };

  const confirmDelete = (processes?: SessionProcessPolicy) => {
    if (
      !deleteTarget?.open ||
      childrenPending ||
      deleteConfirmRequest.current !== null ||
      remove.isPending ||
      batchRunning.held()
    )
      return;
    const confirmation = ++deleteConfirmation.current;
    deleteConfirmRequest.current = confirmation;
    void confirmSessionDelete({
      queryClient,
      target: deleteTarget,
      batchResults,
      includeChildren: includedDeleteTrees !== undefined,
      deletePolicy: deletePolicy.current,
      processes,
      isCurrent: () => confirmation === deleteConfirmation.current,
      setBatchResults,
      setTarget: setDeleteTarget,
      performDelete,
    }).finally(() => {
      if (deleteConfirmRequest.current === confirmation) deleteConfirmRequest.current = null;
    });
  };

  /** Every session went and only subagents failed: a retry deletes just those subagents. */
  const retryOnlySubagents = (processes?: SessionProcessPolicy) => {
    const sessionsFailed = batchResults.some(result => result.status === "failed");
    if (!deleteTarget?.open || sessionsFailed || subagentDeletes.failed.length === 0) return false;
    if (processes) deletePolicy.current = processes;
    const policy = deletePolicy.current;
    void subagentDeletes.run(policy ? { processes: policy } : {}).then(results => {
      const failed = results.flatMap(result => (result.status === "failed" ? [result.id] : []));
      deleteTarget.onSelectionChange?.(failed);
      if (failed.length > 0) return;
      setDeleteTarget(target => (target ? { ...target, open: false } : null));
      reportDeletedSessions(batchResults, results, locale);
    });
    return true;
  };

  const prepareDelete = (
    sessions: readonly SessionPayload[],
    bulk: boolean,
    onSelectionChange?: (ids: readonly string[]) => void,
    subagents: readonly SubagentSelectionEntry[] = []
  ) => {
    if (
      sessions.length === 0 ||
      pendingAction !== null ||
      batchRunning.held() ||
      sessions.some(rowWork.held) ||
      deleteTarget?.open ||
      deleteConfirmRequest.current !== null
    )
      return;
    deleteConfirmation.current++;
    deleteConfirmRequest.current = null;
    deletePolicy.current = undefined;
    setBatchResults([]);
    subagentDeletes.set(subagents);
    prepareDeleteTarget(sessions, bulk, onSelectionChange, () => !batchRunning.held());
  };

  return {
    batchResults,
    actions: {
      pendingAction,
      pendingSessionIds: [...hostSessionIds, ...checkingIds, ...rowWork.workingIds],
      onRename: session => {
        if (pendingAction === null && !batchRunning.held() && !rowWork.held(session)) {
          cancelDeletePrepare();
          rename.open(session);
        }
      },
      onStop: session =>
        askForRow("stop", session, processes =>
          runOnRow("stop", session, () =>
            stop.mutateAsync({ ...withComputer(session), ...(processes ? { processes } : {}) })
          )
        ),
      onArchive: session =>
        askForRow("archive", session, (processes, _readErrors, trees) =>
          runOnRow("archive", session, async () => {
            await archive.mutateAsync(archiveTarget(withComputer(session), processes, trees));
            archiveUndo.offer(withComputer(session), trees);
            await notifyArchived(session, trees);
          })
        ),
      onUnarchive: session => {
        cancelDeletePrepare();
        runOnRow("unarchive", session, () => unarchive.mutateAsync(withComputer(session)));
      },
      onDelete: session => prepareDelete([session], false),
      onStopMany: (sessions, onSettled) => actOnMany("stop", sessions, { onSettled }),
      onArchiveMany: (sessions, onSettled) => actOnMany("archive", sessions, { onSettled }),
      onUnarchiveMany: (sessions, skipped) => actOnMany("unarchive", sessions, { skipped }),
      ...later.handlers,
      onMarkSeen: markSeen.onMarkSeen,
      ...menuBatch,
      onDeleteMany: (sessions, onSelectionChange, subagents) =>
        prepareDelete(sessions, true, onSelectionChange, subagents),
    },
    deleteDialog: {
      open: deleteTarget?.open ?? false,
      session: deleteSession,
      sessions: deleteTarget?.sessions,
      results: deleteTarget?.bulk ? batchResults : undefined,
      ...(subagentDeletes.entries.length > 0
        ? { subagents: { entries: subagentDeletes.entries, results: subagentDeletes.results } }
        : {}),
      isDeleting: remove.isPending || batchAction === "delete" || subagentDeletes.running,
      sideChats: deleteTarget?.sideChats ?? false,
      processCount: deleteTarget?.processCount ?? 0,
      childSessions,
      onOpenChange: open => {
        if (!open && deleteTarget?.open && !remove.isPending && !batchRunning.held()) {
          deleteConfirmation.current++;
          deleteConfirmRequest.current = null;
          const settled = [...batchResults, ...subagentDeletes.results];
          if (settled.some(result => result.status === "failed")) {
            deleteTarget?.onSelectionChange?.(
              settled.flatMap(result => (result.status === "failed" ? [result.id] : []))
            );
          }
          if (deleteTarget.bulk)
            reportDeletedSessions(batchResults, subagentDeletes.results, locale);
          subagentDeletes.clear();
          closeDeleteTarget();
        }
      },
      onConfirm: processes =>
        retryOnlySubagents(processes) ? undefined : confirmDelete(processes),
      onRetry: () => (retryOnlySubagents() ? undefined : confirmDelete()),
    },
    processDialog,
    laterDialog: later.laterDialog,
    renameDialog: rename.dialog,
  };
}
