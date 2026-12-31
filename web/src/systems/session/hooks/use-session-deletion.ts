import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import {
  useIsMutating,
  useMutation,
  useMutationState,
  useQueryClient,
} from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import { sessionKeys } from "../lib/query-keys";
import { discardComposerDraftAttachments } from "../lib/session-composer-attachment-drafts";
import { settleSessionDelete } from "../lib/session-departure-settle";
import { invalidateSessionMutationQueries } from "../lib/session-query-invalidation";
import { sessionRowKey } from "../lib/session-row-ref";
import { withdrawSessionSearches } from "../lib/session-search-removal";
import { startSessionDeparture } from "../stores/session-departures-store";
import { sessionStore } from "../stores/session-store";
import type { SessionPayload } from "../types";
import { requireWorkspace } from "./session-action-workspace";
import { deleteSessionTarget, subagentParentOf } from "./session-delete-request";
import type { SessionActionTarget } from "./use-session-actions";

/** A captured session without a project belongs to User, unlike an absent UI selection. */
function ownerWorkspace(workspaceId: string | null | undefined, locale: Locale): string {
  return requireWorkspace(workspaceId ?? "", locale);
}

/** Keep remote disappearance recovery from racing an operator-owned deletion. */
export function useSessionDeletionPending(
  sessionId: string | null,
  computerId?: ComputerId
): boolean {
  const targetComputer = normalizeComputerId(computerId);
  return (
    useIsMutating({
      mutationKey: sessionKeys.deletions(),
      predicate: mutation => {
        const variables = mutation.state.variables;
        if (typeof variables !== "object" || variables === null || !("id" in variables)) {
          return false;
        }
        const mutationComputer =
          "computerId" in variables
            ? normalizeComputerId(variables.computerId as ComputerId | undefined)
            : normalizeComputerId(undefined);
        return variables.id === sessionId && mutationComputer === targetComputer;
      },
    }) > 0
  );
}

/**
 * True once this client deleted the session: a window still showing it after an
 * operator-owned deletion is retired quietly, never reported as a missing session.
 */
export function useSessionDeletedByOperator(
  sessionId: string | null,
  computerId?: ComputerId
): boolean {
  const targetComputer = normalizeComputerId(computerId);
  return (
    useMutationState({
      filters: {
        mutationKey: sessionKeys.deletions(),
        status: "success",
        predicate: mutation => {
          const variables = mutation.state.variables;
          if (typeof variables !== "object" || variables === null || !("id" in variables)) {
            return false;
          }
          const mutationComputer =
            "computerId" in variables
              ? normalizeComputerId(variables.computerId as ComputerId | undefined)
              : normalizeComputerId(undefined);
          return variables.id === sessionId && mutationComputer === targetComputer;
        },
      },
    }).length > 0
  );
}

/** Captured session ownership and the optional process disposition for deletion. */
export interface DeleteSessionParams extends SessionActionTarget {
  /** Stop or keep the processes the session left running; omitted keeps them. */
  processes?: SessionProcessPolicy;
  /** The children known when asked; present opts into deleting the daemon's current tree. */
  descendants?: readonly SessionPayload[];
  /** A subagent's child session deletes through its subagent, so the roster row goes too. */
  lineage?: SessionPayload["lineage"];
}

/** Deletes the captured owner-scoped target and reconciles detail, catalog, and attention caches. */
export function useDeleteSession(
  options: { onDeleteSuccess?: (session: SessionActionTarget) => void | Promise<void> } = {}
) {
  const locale = useLocale();

  const queryClient = useQueryClient();

  // Capture ownership with the target, not the active profile/workspace at confirmation time.
  return useMutation({
    mutationKey: sessionKeys.deletions(),
    mutationFn: async ({
      processes,
      descendants,
      computerId,
      lineage,
      ...session
    }: DeleteSessionParams) => {
      // A subagent's child session deletes through its roster row, with the answers given.
      await deleteSessionTarget({
        workspaceId: ownerWorkspace(session.workspace_id, locale),
        session: { ...session, lineage },
        processes,
        tree: Boolean(descendants),
        computerId,
      });
    },
    onMutate: async ({ id, workspace_id, descendants, computerId }) => {
      const release = startSessionDeparture("delete", [{ id }, ...(descendants ?? [])], computerId);
      const deleteWorkspaceId = ownerWorkspace(workspace_id, locale);
      const keys = sessionKeys.forComputer(computerId);
      sessionStore.trigger.sessionLiveTailSuspended({
        sessionId: sessionRowKey({ computerId: normalizeComputerId(computerId), sessionId: id }),
      });
      await Promise.all([
        queryClient.cancelQueries({ queryKey: keys.detail(deleteWorkspaceId, id) }),
        queryClient.cancelQueries({ queryKey: keys.byIdRoot(id) }),
      ]);
      return release;
    },
    onSuccess: async (_data, session, release) => {
      withdrawSessionSearches(queryClient, session.computerId);
      const successWorkspaceId = ownerWorkspace(session.workspace_id, locale);
      const keys = sessionKeys.forComputer(session.computerId);
      const targets: SessionActionTarget[] = [
        session,
        ...(session.descendants ?? []).map(descendant =>
          session.computerId ? { ...descendant, computerId: session.computerId } : descendant
        ),
      ];
      await Promise.all(targets.map(target => options.onDeleteSuccess?.(target)));
      const targetComputer = normalizeComputerId(session.computerId);
      for (const { id } of targets) {
        const rowKey = sessionRowKey({ computerId: targetComputer, sessionId: id });
        discardComposerDraftAttachments(rowKey);
        sessionStore.trigger.sessionInteractionRemoved({ sessionId: rowKey });
        queryClient.removeQueries({ queryKey: keys.detail(successWorkspaceId, id) });
        queryClient.removeQueries({ queryKey: keys.byIdRoot(id) });
      }
      await settleSessionDelete(
        queryClient,
        {
          workspaceId: successWorkspaceId,
          sessionIds: targets.map(({ id }) => id),
          computerId: session.computerId,
        },
        release
      );
      void queryClient.invalidateQueries({ queryKey: keys.attentionSummary() });
      const subagentParent = subagentParentOf(session.lineage);
      // The parent's roster pages and branch share this prefix.
      if (subagentParent)
        void queryClient.invalidateQueries({
          queryKey: keys.subagents(successWorkspaceId, subagentParent),
        });
    },
    onSettled: (_data, error, { id, workspace_id, descendants, computerId }, release) => {
      sessionStore.trigger.sessionLiveTailResumed({
        sessionId: sessionRowKey({ computerId: normalizeComputerId(computerId), sessionId: id }),
      });
      if (error) {
        release?.();
        // A failed tree delete can still have removed some of it.
        withdrawSessionSearches(queryClient, computerId);
        for (const target of [{ id }, ...(descendants ?? [])]) {
          void invalidateSessionMutationQueries(
            queryClient,
            ownerWorkspace(workspace_id, locale),
            target.id,
            computerId
          );
        }
      }
    },
  });
}
