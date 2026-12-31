import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";

import { clearSessionParent, setSessionParent } from "../adapters/session-api";
import { invalidateAlwaysOnThreadOwners } from "../lib/always-on-owner";
import { sessionKeys } from "../lib/query-keys";
import { useSessionTitleOf } from "./use-session-display-title";
import { patchCatalogRows } from "../lib/session-catalog-patch";
import {
  cancelCatalogReads,
  invalidateWorkspaceSessionCatalog,
} from "../lib/session-query-invalidation";
import { sessionComputerOf } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";

type ReparentVariables =
  | { kind: "adopt"; session: SessionPayload; parent: SessionPayload; computerId?: ComputerId }
  | { kind: "detach"; session: SessionPayload; computerId?: ComputerId };

function failed(error: unknown) {
  toast.error(m.session_actions_couldnt_move_the_session({}, { locale: getLocale() }), {
    description: error instanceof Error ? error.message : undefined,
  });
}

function workspacePath(session: SessionPayload): string {
  return workspaceSelectorForScope(ownerDataScope(session.workspace_id));
}

/**
 * Nests a top-level session under another (a drop onto its row) and returns a
 * nested child to the top level (Make top-level, and the drop's Undo). Take over
 * uses the same detach request: the daemon turns a stopped spawned worker into a
 * top-level user session. The
 * daemon owns the lineage change and validates it; each request names the
 * session's own profile, so it routes under any profile lens. `blocked` is the
 * host's lineage batch lock: while a batch Make top-level runs, every single move
 * (row menu, drop, toast Undo) is declined so it cannot overlap that batch.
 */
export function useSessionReparent({
  blocked = () => false,
  computerOf,
}: {
  blocked?: () => boolean;
  computerOf?: (session: SessionPayload) => ComputerId | undefined;
} = {}) {
  const locale = useLocale();

  const titleOf = useSessionTitleOf();
  const queryClient = useQueryClient();
  const mutation = useMutation({
    mutationFn: (variables: ReparentVariables) => {
      const remote = isRemoteComputerId(variables.computerId);
      if (variables.kind === "adopt") {
        return remote
          ? setSessionParent(
              workspacePath(variables.session),
              variables.session.id,
              variables.session.profile_name,
              variables.parent.id,
              undefined,
              variables.computerId
            )
          : setSessionParent(
              workspacePath(variables.session),
              variables.session.id,
              variables.session.profile_name,
              variables.parent.id
            );
      }
      return remote
        ? clearSessionParent(
            workspacePath(variables.session),
            variables.session.id,
            variables.session.profile_name,
            undefined,
            variables.computerId
          )
        : clearSessionParent(
            workspacePath(variables.session),
            variables.session.id,
            variables.session.profile_name
          );
    },
    onSuccess: async (session, { computerId }) => {
      queryClient.setQueryData(
        sessionKeys.forComputer(computerId).detail(workspacePath(session), session.id),
        session
      );
      await cancelCatalogReads(queryClient, workspacePath(session), computerId);
      patchCatalogRows(queryClient, computerId, row =>
        row.id === session.id
          ? {
              ...row,
              type: session.type,
              lineage: session.lineage,
              tree_parent_session_id: session.tree_parent_session_id,
            }
          : row
      );
    },
    onSettled: (_data, _error, variables) => {
      // The moved session's own reads and every always-on owner walk through it (#2471 BUG-2).
      void queryClient.invalidateQueries({
        queryKey: sessionKeys.forComputer(variables.computerId).byIdRoot(variables.session.id),
      });
      void invalidateAlwaysOnThreadOwners(queryClient, variables.computerId);
      // The rows already show the move. A wait here would silently ignore the next one.
      void invalidateWorkspaceSessionCatalog(
        queryClient,
        workspacePath(variables.session),
        variables.computerId
      );
    },
  });
  const declined = () => mutation.isPending || blocked();
  const detach = (session: SessionPayload, computerId?: ComputerId) => {
    if (declined()) return;
    const resolvedComputer = computerId ?? computerOf?.(session);
    mutation.mutate(
      { kind: "detach", session, computerId: resolvedComputer },
      {
        onError: failed,
        onSuccess: () =>
          toast.success(
            session.type === "spawned"
              ? m.session_actions_you_took_over_value({ value: titleOf(session) }, { locale })
              : m.session_actions_value_is_top_level_again({ value: titleOf(session) }, { locale })
          ),
      }
    );
  };
  return {
    pending: mutation.isPending,
    detachAsync: (session: SessionPayload, computerId?: ComputerId) =>
      mutation.mutateAsync({
        kind: "detach",
        session,
        computerId: computerId ?? computerOf?.(session),
      }),
    adoptAsync: (session: SessionPayload, parent: SessionPayload, computerId?: ComputerId) => {
      if (sessionComputerOf(session) !== sessionComputerOf(parent)) {
        return Promise.reject(
          new Error(m.session_actions_sessions_stay_on_the_computer_that_runs_them({}, { locale }))
        );
      }
      return mutation.mutateAsync({
        kind: "adopt",
        session,
        parent,
        computerId: computerId ?? computerOf?.(session),
      });
    },
    adopt: (session: SessionPayload, parent: SessionPayload, computerId?: ComputerId) => {
      if (declined()) return;
      if (sessionComputerOf(session) !== sessionComputerOf(parent)) return;
      const resolvedComputer = computerId ?? computerOf?.(session);
      mutation.mutate(
        { kind: "adopt", session, parent, computerId: resolvedComputer },
        {
          onError: failed,
          onSuccess: moved =>
            toast.success(
              m.session_actions_moved_value_under_detail1(
                { value: titleOf(session), detail1: titleOf(parent) },
                { locale }
              ),
              {
                action: {
                  label: m.session_actions_undo({}, { locale }),
                  onClick: () => detach(moved, resolvedComputer),
                },
              }
            ),
        }
      );
    },
    detach,
  };
}
