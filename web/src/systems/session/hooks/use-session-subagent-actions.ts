import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useSelector, useStore } from "@xstate/store-react";
import { use, useCallback } from "react";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { toast } from "@compozy/ui";

import { deleteSubagent, renameSubagent } from "../adapters/subagent-api";
import type { SubagentView } from "../components/subagents/types";
import { SubagentDrawerContext } from "../contexts/subagent-drawer-context";
import type { SessionBatchResult } from "../lib/session-batch";
import type { SessionPayload } from "../types";
import { settleSessionsSeen } from "../lib/session-seen-settle";
import {
  subagentActionErrorMessage,
  subagentSelectionKey,
  subagentSkips,
  type SubagentSelectionEntry,
  type SubagentVerb,
} from "../lib/subagent-selection";
import {
  sessionSubagentActionsLogic,
  type PendingSubagentDelete,
  type SubagentActionScope,
} from "../stores/session-subagent-actions-store";
import type { SubagentSelectionRegistryStore } from "../stores/subagent-selection-registry-store";
import {
  markSubagentSeen,
  refreshSubagentParents,
  reportSubagentBatch,
  runSubagentBatch,
  runSubagentVerb,
} from "./subagent-action-runner";

export type { SubagentActionScope } from "../stores/session-subagent-actions-store";

/** One row of a selection's delete confirmation and its latest receipt. */
export interface SubagentDeleteRow {
  key: string;
  subagent: SubagentView;
  result?: SessionBatchResult;
}

/** The confirmation a subagent delete shows; `failure` stays on screen with the dialog open. */
export interface SubagentDeleteDialogModel {
  open: boolean;
  /** The single row, or the first of a selection. */
  subagent: SubagentView | null;
  /** Present when the confirmation deletes a selection of subagents. */
  rows?: readonly SubagentDeleteRow[];
  isDeleting: boolean;
  failure: string | null;
  onOpenChange: (open: boolean) => void;
  onConfirm: () => void;
}

export interface SubagentRenameDialogModel {
  open: boolean;
  subagent: SubagentView | null;
  isRenaming: boolean;
  failure: string | null;
  onOpenChange: (open: boolean) => void;
  onConfirm: (title: string) => void;
}

/** The selection verbs a subagent member takes besides delete. */
export type SubagentBulkVerb = Exclude<SubagentVerb, "delete">;

export interface SessionSubagentActionsModel {
  /** The row whose delete confirmation is open, or null. */
  deleteTarget: SubagentView | null;
  openDelete: (subagent: SubagentView, scope: SubagentActionScope) => void;
  /** Opens one confirmation for a selection of subagents; failures stay selected. */
  openDeleteMany: (
    entries: readonly SubagentSelectionEntry[],
    onSelectionChange?: (remainingKeys: readonly string[]) => void
  ) => void;
  /** Cancels a live delegated row; the parent stream settles the roster. */
  stop: (subagent: SubagentView, scope: SubagentActionScope) => void;
  openRename: (subagent: SubagentView, scope: SubagentActionScope) => void;
  /** Archive, unarchive or mark seen on one row; a refusal reads as a toast. */
  act: (verb: SubagentBulkVerb, subagent: SubagentView, scope: SubagentActionScope) => void;
  /** Runs a verb over a selection with per-row receipts; skipped rows are named in the toast. */
  actOnMany: (
    verb: SubagentBulkVerb,
    entries: readonly SubagentSelectionEntry[],
    onRemoved?: (keys: readonly string[]) => void
  ) => void;
  /** A selection batch or a single delete is running. */
  pending: boolean;
  dialog: SubagentDeleteDialogModel;
  renameDialog: SubagentRenameDialogModel;
}

/** A rail row always carries both ids and a profile; an empty scope disables the mutations. */
function hasSubagentScope(scope: SubagentActionScope): boolean {
  return (
    scope.workspaceId.trim() !== "" && scope.sessionId.trim() !== "" && scope.profile.trim() !== ""
  );
}

const entryOf = (subagent: SubagentView, scope: SubagentActionScope): SubagentSelectionEntry => ({
  key: subagentSelectionKey(scope, subagent.id),
  subagent,
  scope,
});

const childSessionIds = (entries: readonly SubagentSelectionEntry[]): string[] =>
  entries.flatMap(({ subagent }) => subagent.child_session_id ?? []);

/**
 * The rail's subagent verbs: Rename, Mark seen, Stop, Archive, Unarchive and Delete, for one
 * row or a selection. The caller supplies each row's scope, so this owner lives above the threads
 * and outlives the branch whose row opened a dialog. A delete or archive drops the row from the
 * rail registry, then rereads that parent's roster, the catalogs and Needs you. Dialog state lives
 * in the owning XState store.
 */
export function useSessionSubagentActions(
  registry?: SubagentSelectionRegistryStore
): SessionSubagentActionsModel {
  const locale = useLocale();

  const drawer = use(SubagentDrawerContext);
  const queryClient = useQueryClient();
  const store = useStore(sessionSubagentActionsLogic);
  const { pending, pendingMany, failure, renaming, renameFailure, batching, batchResults } =
    useSelector(store, snapshot => snapshot.context);
  // Guards read the store, not the render: two clicks before a render must not start two runs.
  const batchRunning = useCallback(() => store.getSnapshot().context.batching, [store]);
  const publishResults = useCallback(
    (results: readonly SessionBatchResult[]) => store.trigger.batchProgressed({ results }),
    [store]
  );

  /** Rows that left the rail: out of the registry and the drawer. */
  const forgetRows = useCallback(
    (entries: readonly SubagentSelectionEntry[]) => {
      registry?.trigger.removed({ targets: entries });
      const selected = drawer?.store.getSnapshot().context.selected;
      if (
        selected &&
        entries.some(
          ({ subagent, scope }) =>
            selected.workspaceId === scope.workspaceId &&
            selected.subagent.id === subagent.id &&
            normalizeComputerId(selected.computerId) === normalizeComputerId(scope.computerId)
        )
      )
        drawer?.store.trigger.closed();
    },
    [drawer, registry]
  );

  /** Rows that left the rail: out of the roster cache too. */
  const settleRemoved = useCallback(
    (entries: readonly SubagentSelectionEntry[], verb: "archive" | "unarchive" | "delete") => {
      refreshSubagentParents(
        queryClient,
        entries,
        verb === "delete"
          ? { removedIds: new Set(entries.map(entry => entry.subagent.id)) }
          : { archivedAt: verb === "archive" ? new Date().toISOString() : null }
      );
      forgetRows(entries);
    },
    [forgetRows, queryClient]
  );

  const deletion = useMutation({
    mutationFn: ({ subagent, scope }: PendingSubagentDelete) =>
      isRemoteComputerId(scope.computerId)
        ? deleteSubagent(scope.workspaceId, subagent.id, scope.profile, undefined, scope.computerId)
        : deleteSubagent(scope.workspaceId, subagent.id, scope.profile),
    onSuccess: (_data, { subagent, scope }) => {
      const entries = [entryOf(subagent, scope)];
      refreshSubagentParents(queryClient, entries, { removedIds: new Set([subagent.id]) });
      forgetRows(entries);
      store.trigger.deleteClosed();
    },
    onError: error => {
      console.error("Failed to delete subagent", error);
      store.trigger.deleteFailed({
        failure: error instanceof Error && error.message ? error.message : null,
      });
      toast.error(m.session_actions_could_not_delete_subagent({}, { locale }));
    },
  });

  const rename = useMutation({
    mutationFn: ({ subagent, scope, title }: PendingSubagentDelete & { title: string }) =>
      renameSubagent(
        scope.workspaceId,
        subagent.id,
        scope.profile,
        title,
        isRemoteComputerId(scope.computerId) ? scope.computerId : undefined
      ),
    onSuccess: ({ title }, { subagent, scope }) => {
      refreshSubagentParents(queryClient, [entryOf(subagent, scope)], { title });
      store.trigger.renameClosed();
    },
    onError: error => {
      store.trigger.renameFailed({
        failure: subagentActionErrorMessage(
          error,
          m.session_actions_couldnt_rename_the_subagent({}, { locale }),
          locale
        ),
      });
    },
  });

  const openDelete = useCallback(
    (subagent: SubagentView, scope: SubagentActionScope) => {
      store.trigger.deleteOpened({ pending: { subagent, scope } });
    },
    [store]
  );

  const openDeleteMany = useCallback(
    (
      entries: readonly SubagentSelectionEntry[],
      onSelectionChange?: (remainingKeys: readonly string[]) => void
    ) => {
      if (entries.length === 0 || batchRunning()) return;
      store.trigger.deleteManyOpened({ pendingMany: { entries, onSelectionChange } });
    },
    [batchRunning, store]
  );

  const deleting = deletion.isPending || (batching && pendingMany !== null);

  const onOpenChange = useCallback(
    (open: boolean) => {
      if (open) return;
      // The dialog owns the wait: a dismissal during the request would hide its outcome.
      if (deleting) return;
      store.trigger.deleteClosed();
    },
    [deleting, store]
  );

  /** Deletes the selection, or retries only its failures, and keeps the failed rows selected. */
  const confirmMany = () => {
    const current = store.getSnapshot().context;
    const many = current.pendingMany;
    if (!many || current.batching) return;
    const failed = new Set(
      current.batchResults.flatMap(result => (result.status === "failed" ? [result.id] : []))
    );
    const targets =
      failed.size > 0 ? many.entries.filter(entry => failed.has(entry.key)) : many.entries;
    store.trigger.batchStarted();
    void runSubagentBatch(
      {
        verb: "delete",
        entries: targets,
        previous: current.batchResults,
        onProgress: publishResults,
      },
      locale
    )
      .then(results => {
        const doneKeys = new Set(
          results.flatMap(result => (result.status === "done" ? [result.id] : []))
        );
        settleRemoved(
          targets.filter(entry => doneKeys.has(entry.key)),
          "delete"
        );
        const remaining = results.flatMap(result =>
          result.status === "failed" ? [result.id] : []
        );
        many.onSelectionChange?.(remaining);
        publishResults(results);
        if (remaining.length === 0) {
          reportSubagentBatch("delete", results, many.entries, undefined, locale);
          store.trigger.deleteClosed();
        }
      })
      .finally(() => store.trigger.batchSettled());
  };

  const onConfirm = () => {
    if (pendingMany) {
      confirmMany();
      return;
    }
    if (!pending || !hasSubagentScope(pending.scope) || deletion.isPending) return;
    deletion.mutate(pending);
  };

  const stop = useCallback(
    (subagent: SubagentView, scope: SubagentActionScope) => {
      if (!hasSubagentScope(scope)) return;
      void runSubagentVerb("stop", entryOf(subagent, scope))
        .then(() => refreshSubagentParents(queryClient, [entryOf(subagent, scope)]))
        .catch(error => {
          console.error("Failed to stop subagent", error);
          toast.error(m.session_actions_could_not_stop_subagent({}, { locale }));
        });
    },
    [queryClient, locale]
  );

  const act = useCallback(
    (verb: SubagentBulkVerb, subagent: SubagentView, scope: SubagentActionScope) => {
      if (verb === "stop") {
        stop(subagent, scope);
        return;
      }
      if (!hasSubagentScope(scope)) return;
      const entry = entryOf(subagent, scope);
      const settled =
        verb === "mark-seen"
          ? markSubagentSeen(entry).then(confirmed =>
              settleSessionsSeen(queryClient, {
                computerId: scope.computerId,
                workspaceId: scope.workspaceId,
                sessionIds: childSessionIds([entry]),
                parentId: scope.sessionId,
                confirmed: confirmed ? [confirmed] : [],
              })
            )
          : // An archived subagent leaves its parent's fold, like an archived child session.
            runSubagentVerb(verb, entry).then(() => settleRemoved([entry], verb));
      void settled.catch(error => {
        const fallback = SINGLE_FAILED[verb]({}, { locale });
        toast.error(fallback, {
          description: subagentActionErrorMessage(error, fallback, locale),
        });
      });
    },
    [queryClient, settleRemoved, stop, locale]
  );

  const actOnMany = useCallback(
    (
      verb: SubagentBulkVerb,
      entries: readonly SubagentSelectionEntry[],
      onRemoved?: (keys: readonly string[]) => void
    ) => {
      if (batchRunning()) return;
      const { eligible, skipped } = subagentSkips(verb, entries, locale);
      if (eligible.length === 0) {
        reportSubagentBatch(verb, [], entries, skipped, locale);
        return;
      }
      store.trigger.batchStarted();
      const answers: { session: SessionPayload; computerId?: ComputerId }[] = [];
      void runSubagentBatch(
        {
          verb,
          entries: eligible,
          onSeen: (session, { scope }) => answers.push({ session, computerId: scope.computerId }),
        },
        locale
      )
        .then(results => {
          const doneKeys = new Set(
            results.flatMap(result => (result.status === "done" ? [result.id] : []))
          );
          const done = eligible.filter(entry => doneKeys.has(entry.key));
          if (verb === "archive" || verb === "unarchive") {
            settleRemoved(done, verb);
            onRemoved?.(done.map(entry => entry.key));
          } else if (verb === "mark-seen") {
            for (const computerId of new Set(eligible.map(entry => entry.scope.computerId))) {
              const here = done.filter(entry => entry.scope.computerId === computerId);
              void settleSessionsSeen(queryClient, {
                computerId,
                sessionIds: childSessionIds(here),
                // More than one session rereads every parent.
                parentId: here.length === 1 ? here[0]!.scope.sessionId : undefined,
                confirmed: answers.flatMap(answer =>
                  answer.computerId === computerId ? answer.session : []
                ),
              });
            }
          } else refreshSubagentParents(queryClient, eligible);
          reportSubagentBatch(verb, results, entries, skipped, locale);
        })
        .finally(() => store.trigger.batchSettled());
    },
    [batchRunning, queryClient, settleRemoved, store, locale]
  );

  const manyRows: readonly SubagentDeleteRow[] | undefined = pendingMany
    ? pendingMany.entries.map(entry => ({
        key: entry.key,
        subagent: entry.subagent,
        result: batchResults.find(result => result.id === entry.key),
      }))
    : undefined;
  const failedMany = batchResults.filter(result => result.status === "failed").length;

  return {
    deleteTarget: pending?.subagent ?? null,
    openDelete,
    openDeleteMany,
    stop,
    openRename: (subagent, scope) => {
      if (hasSubagentScope(scope)) store.trigger.renameOpened({ renaming: { subagent, scope } });
    },
    act,
    actOnMany,
    pending: batching || deletion.isPending,
    dialog: {
      open: pending !== null || pendingMany !== null,
      subagent: pending?.subagent ?? pendingMany?.entries[0]?.subagent ?? null,
      ...(manyRows && manyRows.length > 1 ? { rows: manyRows } : {}),
      isDeleting: deleting,
      failure:
        pendingMany && !batching && failedMany > 0
          ? m.session_actions_failed_many_couldnt_be_deleted_they_stay_selected(
              { failed_many: failedMany },
              { locale }
            )
          : failure,
      onOpenChange,
      onConfirm,
    },
    renameDialog: {
      open: renaming !== null,
      subagent: renaming?.subagent ?? null,
      isRenaming: rename.isPending,
      failure: renameFailure,
      onOpenChange: open => {
        if (!open && !rename.isPending) store.trigger.renameClosed();
      },
      onConfirm: title => {
        if (!renaming || rename.isPending) return;
        rename.mutate({ ...renaming, title });
      },
    },
  };
}

const SINGLE_FAILED: Record<
  Exclude<SubagentBulkVerb, "stop">,
  typeof m.session_actions_could_not_archive_subagent
> = {
  archive: m.session_actions_could_not_archive_subagent,
  unarchive: m.session_actions_could_not_unarchive_subagent,
  "mark-seen": m.session_actions_could_not_mark_subagent_as_seen,
};
