import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { isSessionNotFound, SessionApiError } from "../adapters/session-api-errors";
import { unarchiveSession } from "../adapters/session-archive-api";
import { renameSession, stopSession } from "../adapters/session-lifecycle-api";
import {
  deleteSessionSide,
  type PromoteSessionSideResult,
  promoteSessionSide,
  SessionSideDeletePartialError,
  type SessionSideItem,
} from "../adapters/session-side-api";
import { sessionKeys } from "../lib/query-keys";
import { isSessionSidesQuery, sessionSidesRawOptions } from "../lib/session-side-query-options";

/**
 * How a side-only delete settled (`_uiux.md` S4): `deleted`; `changed` when the family grew since
 * the dialog opened (`409 session_side_family_changed`), with the reread row the operator must
 * confirm again (null when the reread failed); `gone` when the side chat was promoted, is no
 * longer a side chat, or no longer exists; `cleanup-failed` when the family was deleted but its
 * cleanup failed (`500 session_delete_partial`, `post_commit_cleanup`); `restore-failed` when
 * nothing was deleted but some files were not restored (`rollback_failed`), so the files need a
 * check before any retry; `failed` otherwise, including a rolled-back delete the operator can retry.
 */
export type SideChatDeleteOutcome =
  | { kind: "deleted" }
  | { kind: "changed"; side: SessionSideItem | null }
  | { kind: "gone" }
  | { kind: "cleanup-failed"; message: string }
  | { kind: "restore-failed"; message: string }
  | { kind: "failed"; message: string | null };

/** The outcome of a refused delete; null when the family changed and the preview must be reread. */
function deleteOutcome(error: unknown): SideChatDeleteOutcome | null {
  if (error instanceof SessionSideDeletePartialError) {
    if (error.phase === "post_commit_cleanup") {
      return { kind: "cleanup-failed", message: error.message };
    }
    if (error.phase === "rollback_failed")
      return { kind: "restore-failed", message: error.message };
    return { kind: "failed", message: error.message };
  }
  if (error instanceof SessionApiError) {
    if (error.code === "session_side_family_changed") return null;
    if (error.code === "session_not_side" || isSessionNotFound(error.status, error.code))
      return { kind: "gone" };
  }
  return { kind: "failed", message: null };
}

/**
 * The side chat lifecycle actions beside Close (`_uiux.md` S1/S4): rename, standalone Stop,
 * Reopen, Promote to session, and the explicit side-only Delete. Every action rereads the
 * parent's side lists (open and closed) and the side chat's own detail.
 */
export function useSideChatLifecycle({
  workspaceId,
  parentSessionId,
  profile,
  computerId: ownerComputerId,
}: {
  workspaceId: string;
  parentSessionId: string;
  profile: string;
  /** Computer of the session. Absent: the computer of the window. */
  computerId?: ComputerId;
}) {
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId(ownerComputerId);
  const keys = sessionKeys.forComputer(computerId);
  const reread = (sideId: string) => {
    void queryClient.invalidateQueries({
      predicate: query => isSessionSidesQuery(query.queryKey, parentSessionId, computerId),
    });
    void queryClient.invalidateQueries({ queryKey: keys.detail(workspaceId, sideId) });
  };
  /**
   * The delete preview after a family change: one explicit read of the complete list (closed side
   * chats included), so a side chat deleted from the Closed popover refreshes too, even when no
   * mounted query watches that list. Null when the read fails: the dialog stays unconfirmable.
   */
  const rereadDeletePreview = async (sideId: string): Promise<SideChatDeleteOutcome> => {
    const options = sessionSidesRawOptions(workspaceId, parentSessionId, {
      archived: true,
      computerId,
    });
    try {
      // A read already on its way may have started before the family changed: drop it, so the
      // preview comes from a read that starts after the refusal.
      await queryClient.cancelQueries({ queryKey: options.queryKey, exact: true });
      const { sides } = await queryClient.fetchQuery({ ...options, staleTime: 0 });
      const side = sides.find(item => item.id === sideId);
      if (!side) return { kind: "gone" };
      return { kind: "changed", side };
    } catch {
      return { kind: "changed", side: null };
    }
  };

  const rename = useMutation<unknown, Error, { sideId: string; name: string }>({
    mutationFn: ({ sideId, name }) =>
      renameSession(workspaceId, sideId, profile, { name }, undefined, computerId),
    onSettled: (_data, _error, { sideId }) => reread(sideId),
  });
  const stop = useMutation<unknown, Error, { sideId: string }>({
    mutationFn: ({ sideId }) => stopSession(workspaceId, sideId, profile, {}, computerId),
    onSettled: (_data, _error, { sideId }) => reread(sideId),
  });
  const reopen = useMutation<unknown, Error, { sideId: string }>({
    mutationFn: ({ sideId }) =>
      unarchiveSession(workspaceId, sideId, profile, undefined, computerId),
    onSettled: (_data, _error, { sideId }) => reread(sideId),
  });
  const promote = useMutation<PromoteSessionSideResult, Error, { sideId: string }>({
    mutationFn: ({ sideId }) =>
      promoteSessionSide(workspaceId, sideId, { profile }, undefined, computerId),
    onSuccess: result =>
      queryClient.setQueryData(keys.detail(workspaceId, result.session.id), result.session),
    onSettled: (_data, _error, { sideId }) => {
      reread(sideId);
      // The promoted side chat is a root session now: session lists show it.
      void queryClient.invalidateQueries({ queryKey: keys.lists() });
    },
  });
  const remove = useMutation<unknown, Error, { side: SessionSideItem }>({
    mutationFn: ({ side }) =>
      deleteSessionSide(
        workspaceId,
        parentSessionId,
        side.id,
        { expectedFamilyRevision: side.delete_family_revision, profile },
        undefined,
        computerId
      ),
    onSuccess: (_data, { side }) => reread(side.id),
  });

  const deleteSide = async (side: SessionSideItem): Promise<SideChatDeleteOutcome> => {
    try {
      await remove.mutateAsync({ side });
      return { kind: "deleted" };
    } catch (error) {
      const outcome = deleteOutcome(error);
      reread(side.id);
      return outcome ?? rereadDeletePreview(side.id);
    }
  };

  return { rename, stop, reopen, promote, deleteSide, deleting: remove.isPending };
}
