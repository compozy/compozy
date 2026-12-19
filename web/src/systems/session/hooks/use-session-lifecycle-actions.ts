import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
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
import { sessionComputerOf, sessionRowKeyFor } from "../lib/session-row-ref";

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
  useRenameSession,
  useStopSession,
  useUnarchiveSession,
} from "./use-session-actions";
import { confirmSessionDelete } from "./session-delete-confirmation";
import { useSessionDeleteTarget } from "./use-session-delete-target";
import {
  archiveTarget,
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
import { useSessionDeleteSubagents } from "./use-session-delete-subagents";
import type { SubagentSelectionEntry } from "../lib/subagent-selection";
import type {
  SessionBatchExtras,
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

/**
 * Owns the mutation and confirmation state behind session-list lifecycle menus.
 * Lists stay presentational and their host keeps one shared delete confirmation.
 */
export function useSessionLifecycleActions(
  options: Parameters<typeof useDeleteSession>[0] & {
    /** The host whose lifetime owns archive requests, independent of their targets. */
    archiveRequestOwnerId?: string;
    /** Each session this host archived, single or batched, once the daemon confirmed it. */
    onArchiveSuccess?: (session: SessionPayload) => void | Promise<void>;
    /** Each session this host moved to Later, single or batched, once the daemon confirmed it. */
    onLaterSuccess?: (session: SessionPayload) => void;
    /** Resolves which computer owns a session row; defaults to row provenance or local. */
    computerOf?: (session: SessionPayload) => ComputerId | undefined;
    /** Display name for a remote computer id when reporting multi-computer batch failures. */
    computerNameOf?: (computerId: ComputerId) => string | undefined;
  } = {}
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
  const rowComputerId = (session: SessionPayload): ComputerId | undefined => {
    const resolved = computerOf?.(session) ?? sessionComputerOf(session);
    return isRemoteComputerId(resolved) ? resolved : undefined;
  };
  const withComputer = <T extends SessionPayload>(session: T): T & { computerId?: ComputerId } => {
    const targetComputer = rowComputerId(session);
    return targetComputer ? { ...session, computerId: targetComputer } : session;
  };
  const stop = useStopSession();
  const archive = useArchiveSession({ requestOwnerId: archiveRequestOwnerId });
  const unarchive = useUnarchiveSession();
  const remove = useDeleteSession(deleteOptions);
  const rename = useRenameSession();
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
  const [renameTarget, setRenameTarget] = useState<SessionPayload | null>(null);
  // The answer a delete got, so a retry of its failures repeats it.
  const deletePolicy = useRef<SessionProcessPolicy | undefined>(undefined);

  const pendingMutation = (
    [
      ["rename", rename],
      ["stop", stop],
      ["archive", archive],
      ["unarchive", unarchive],
      ["delete", remove],
    ] as const
  ).find(([, mutation]) => mutation.isPending);
  const ownPending = batchAction ?? pendingMutation?.[0] ?? null;
  const later = useSessionLaterActions({
    busy: ownPending !== null,
    batchRunning,
    onMovedToLater: onLaterSuccess,
    computerOf: rowComputerId,
    computerNameOf,
  });
  const markSeen = useMarkSessionSeenAction(rowComputerId);
  const menuBatch = useSessionBatchMenuActions(
    ownPending !== null || later.pendingAction !== null,
    batchRunning,
    setBatchAction,
    setBatchResults,
    rowComputerId,
    computerNameOf
  );
  const pendingAction = ownPending ?? later.pendingAction;
  const pendingSessionIds = lifecyclePendingSessionIds({
    batching: batchAction !== null,
    batchResults,
    ownPending: ownPending !== null,
    mutationSessionId: pendingMutation?.[1].variables
      ? sessionRowKeyFor(pendingMutation[1].variables)
      : undefined,
    laterSessionIds: later.pendingSessionIds,
  });

  const notifyArchived = (session: SessionPayload, trees?: SessionTrees) =>
    notifyArchivedSessions(queryClient, session, trees, onArchiveSuccess);

  /** Lock lifecycle controls until the bounded batch has settled every target. */
  const runBatch = async (
    action: "stop" | "archive" | "unarchive" | "delete",
    sessions: readonly SessionPayload[],
    previous: readonly SessionBatchResult[] = [],
    processes?: SessionProcessPolicy,
    readErrors: ReadonlyMap<string, unknown> = new Map(),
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
    const { eligible, skipped } = splitBatchTargets(action, sessions, alsoSkipped);
    if (eligible.length === 0) {
      onSettled?.([]);
      const skipNote = batchSkipNote(skipped);
      if (skipNote)
        toast.info(
          m.session_actions_no_sessions_value({ value: batchVerbPast(action) }, { locale }),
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
        reportBatch(action, results, eligible, skipped, computerNameOf, titleOf);
        onSettled?.(results);
      });
    };
    if (action === "unarchive") run();
    else askAboutProcesses(action, eligible, run);
  };

  const { askAboutProcesses, processDialog } = useSessionProcessChoice({
    queryClient,
    pendingAction,
    batchRunning,
    cancelDeletePrepare,
  });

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
      reportDeletedSessions(results, subagentResults);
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
        onError: error => reportActionError("delete", error),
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
      reportDeletedSessions(batchResults, results);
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

  /** Dismiss only the rename target whose mutation succeeded. */
  const confirmRename = (name: string) => {
    if (!renameTarget || rename.isPending) return;
    const renameKey = sessionRowKeyFor(renameTarget);
    rename.mutate(
      { ...withComputer(renameTarget), name },
      {
        onError: error => reportActionError("rename", error),
        onSuccess: () => {
          setRenameTarget(current =>
            current && sessionRowKeyFor(current) === renameKey ? null : current
          );
        },
      }
    );
  };

  return {
    batchResults,
    actions: {
      pendingAction,
      pendingSessionIds,
      onRename: session => {
        if (pendingAction === null && !batchRunning.held()) {
          cancelDeletePrepare();
          setRenameTarget(session);
        }
      },
      onStop: session =>
        void askAboutProcesses("stop", [session], processes =>
          stop.mutate(
            { ...withComputer(session), ...(processes ? { processes } : {}) },
            { onError: error => reportActionError("stop", error) }
          )
        ),
      onArchive: session =>
        void askAboutProcesses("archive", [session], (processes, _readErrors, trees) =>
          archive.mutate(archiveTarget(withComputer(session), processes, trees), {
            onError: error => reportActionError("archive", error),
            onSuccess: () => void notifyArchived(session, trees),
          })
        ),
      onUnarchive: session => {
        cancelDeletePrepare();
        unarchive.mutate(withComputer(session), {
          onError: error => reportActionError("unarchive", error),
        });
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
          if (deleteTarget.bulk) reportDeletedSessions(batchResults, subagentDeletes.results);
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
    renameDialog: {
      open: renameTarget !== null,
      session: renameTarget,
      isRenaming: rename.isPending,
      onOpenChange: open => {
        if (!open && !rename.isPending) setRenameTarget(null);
      },
      onConfirm: confirmRename,
    },
  };
}
