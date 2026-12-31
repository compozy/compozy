import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useMutation, useMutationState, useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import {
  archiveStoppedSessions,
  unarchiveSession,
  type ArchiveStoppedScope,
  type SessionArchiveStoppedResponse,
} from "../adapters/session-archive-api";
import { sessionKeys } from "../lib/query-keys";
import {
  archiveStoppedOutcome,
  archiveStoppedScopeKey,
  archiveStoppedUndoOutcome,
  archiveStoppedUndoPlan,
} from "../lib/session-archive-stopped";
import { runSessionBatch } from "../lib/session-batch";
import { patchCatalogRows } from "../lib/session-catalog-patch";
import { cancelCatalogReads } from "../lib/session-query-invalidation";

const ARCHIVE_STOPPED_KEY = [...sessionKeys.all, "archive-stopped"] as const;

export interface ArchiveStoppedModel {
  /** Archives the scope's stopped threads; ignored while a run for that scope is in flight. */
  archiveStopped: (scope: ArchiveStoppedScope) => void;
  /** A run for the scope is in flight, in this or any other surface of the window. */
  running: (scope: ArchiveStoppedScope) => boolean;
}

/** One run: the profile it archives in, so Undo and the in-flight state stay with that profile. */
interface ArchiveStoppedRun {
  profile: string;
  scope: ArchiveStoppedScope;
  computerId: ComputerId;
}

function errorText(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback;
}

/**
 * "Archive stopped" for one profile (#1924): one daemon pass over a project or every project,
 * a toast with the count and skip summary, and Undo that restores exactly the reported ids.
 * The in-flight state is the mutation cache's, so every menu reading a scope agrees.
 */
export function useArchiveStopped(profile: string, computerId?: ComputerId): ArchiveStoppedModel {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const resolvedComputer = normalizeComputerId(computerId);
  const keys = sessionKeys.forComputer(resolvedComputer);
  const inFlight = useMutationState({
    filters: {
      mutationKey: ARCHIVE_STOPPED_KEY,
      status: "pending",
      predicate: mutation => {
        const variables = mutation.state.variables as ArchiveStoppedRun;
        return variables.profile === profile && variables.computerId === resolvedComputer;
      },
    },
    select: mutation =>
      archiveStoppedScopeKey((mutation.state.variables as ArchiveStoppedRun).scope),
  });
  // A read that starts after the change: a list fetch already in flight may predate it.
  const refreshLists = () =>
    void queryClient.invalidateQueries({ queryKey: keys.lists() }, { cancelRefetch: true });

  const undo = (
    report: SessionArchiveStoppedResponse,
    runProfile: string,
    runComputer: ComputerId
  ) => {
    const { ids, threadOf } = archiveStoppedUndoPlan(report);
    const workspaceOf = new Map(
      report.archived.flatMap(thread =>
        thread.restore_ids.map(id => [id, thread.workspace_id] as const)
      )
    );
    const runRemote = isRemoteComputerId(runComputer);
    // One lane per thread runs its ids in order, root first; threads run side by side.
    void runSessionBatch({
      action: "unarchive",
      ids,
      previous: [],
      coveredBy: threadOf,
      execute: id =>
        runRemote
          ? unarchiveSession(workspaceOf.get(id)!, id, runProfile, undefined, runComputer)
          : unarchiveSession(workspaceOf.get(id)!, id, runProfile),
      onProgress: () => {},
    }).then(results => {
      refreshLists();
      const outcome = archiveStoppedUndoOutcome(report, results, locale);
      if (outcome.ok) toast.success(outcome.title);
      else toast.error(outcome.title, { description: outcome.description });
    });
  };

  const mutation = useMutation({
    mutationKey: ARCHIVE_STOPPED_KEY,
    mutationFn: (run: ArchiveStoppedRun) =>
      isRemoteComputerId(run.computerId)
        ? archiveStoppedSessions(run.profile, run.scope, undefined, run.computerId)
        : archiveStoppedSessions(run.profile, run.scope),
    onSuccess: async (report, run) => {
      const archived = new Set(report.archived.flatMap(thread => thread.session_ids));
      await cancelCatalogReads(queryClient, undefined, run.computerId);
      const at = new Date().toISOString();
      patchCatalogRows(queryClient, run.computerId, row =>
        archived.has(row.id)
          ? { ...row, archived_at: at, later: undefined, returned_from_later_at: undefined }
          : row
      );
      refreshLists();
      const outcome = archiveStoppedOutcome(report, locale);
      const action = {
        label: m.session_actions_undo({}, { locale }),
        onClick: () => undo(report, run.profile, run.computerId),
      };
      if (outcome.kind === "empty") {
        toast.message(m.session_actions_no_stopped_threads_to_archive({}, { locale }), {
          description: outcome.description,
        });
      } else if (outcome.kind === "archived") {
        toast.success(outcome.title, { description: outcome.description, action });
      } else {
        toast.error(outcome.title, {
          description: outcome.description,
          ...(outcome.undoable ? { action } : {}),
        });
      }
    },
    onError: error =>
      toast.error(
        errorText(error, m.session_actions_couldnt_archive_stopped_threads({}, { locale }))
      ),
  });

  const running = (scope: ArchiveStoppedScope) => inFlight.includes(archiveStoppedScopeKey(scope));
  return {
    archiveStopped: scope => {
      if (!running(scope)) mutation.mutate({ profile, scope, computerId: resolvedComputer });
    },
    running,
  };
}
