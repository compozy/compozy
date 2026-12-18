import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { SessionApiError } from "../adapters/session-api-errors";
import { unarchiveSession } from "../adapters/session-archive-api";
import { renameSession, stopSession } from "../adapters/session-lifecycle-api";
import {
  deleteSessionSide,
  type PromoteSessionSideResult,
  promoteSessionSide,
  type SessionSideItem,
} from "../adapters/session-side-api";
import { sessionKeys } from "../lib/query-keys";
import { isSessionSidesQuery } from "../lib/session-side-query-options";

/**
 * How a side-only delete settled (`_uiux.md` S4): `deleted`; `changed` when the family grew since
 * the list was read (`409 session_side_family_changed`, the dialog re-confirms); `gone` when the
 * side chat was promoted or is no longer a side chat (`409 session_not_side`); `failed` otherwise,
 * including a partial cleanup (`500 session_delete_partial`).
 */
export type SideChatDeleteOutcome =
  | { kind: "deleted" }
  | { kind: "changed" }
  | { kind: "gone" }
  | { kind: "failed"; message: string | null };

function deleteOutcome(error: unknown): SideChatDeleteOutcome {
  if (error instanceof SessionApiError) {
    if (error.code === "session_side_family_changed") return { kind: "changed" };
    if (error.code === "session_not_side") return { kind: "gone" };
    if (error.code === "session_delete_partial") return { kind: "failed", message: error.message };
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
}: {
  workspaceId: string;
  parentSessionId: string;
  profile: string;
}) {
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const keys = sessionKeys.forComputer(computerId);
  const reread = (sideId: string) => {
    void queryClient.invalidateQueries({
      predicate: query => isSessionSidesQuery(query.queryKey, parentSessionId, computerId),
    });
    void queryClient.invalidateQueries({ queryKey: keys.detail(workspaceId, sideId) });
  };
  /** The side lists only: the delete preview refreshes before the operator re-confirms. */
  const rereadSides = () =>
    queryClient.refetchQueries({
      predicate: query => isSessionSidesQuery(query.queryKey, parentSessionId, computerId),
    });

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
      if (outcome.kind === "changed") await rereadSides();
      else reread(side.id);
      return outcome;
    }
  };

  return { rename, stop, reopen, promote, deleteSide, deleting: remove.isPending };
}
