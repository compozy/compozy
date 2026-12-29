import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";
import { stopSession } from "../adapters/session-lifecycle-api";
import { cancelSubagent } from "../adapters/subagent-api";
import type { SubagentView } from "../components/subagents/types";
import { sessionDescendantsOptions } from "../lib/query-options";
import { invalidateSessionMutationQueries } from "../lib/session-query-invalidation";
import { sessionSidesOptions } from "../lib/session-side-query-options";
import { isLiveChild } from "../lib/session-tree";
import { useSubagentRosterContext } from "./use-subagent-roster-context";

/**
 * The live work that a stopped turn leaves behind, with one stop for all of it.
 * An absent owner computer is the computer of the window.
 * Side chats have their own catalog. A delegation and its session share one stop target.
 */
export function useStoppedTurnChildren(
  profile: string,
  waiting: readonly SubagentView[],
  ownerComputerId?: ComputerId
) {
  const locale = useLocale();
  const computerId = useCurrentComputerId(ownerComputerId);
  const client = useQueryClient();
  const { workspaceId, sessionId } = useSubagentRosterContext();
  const tree = useQuery({
    ...sessionDescendantsOptions(
      { workspace_id: workspaceId, id: sessionId, profile_name: profile },
      computerId
    ),
    retry: false,
    refetchInterval: query => (query.state.data?.some(isLiveChild) ? 5000 : false),
  });
  const sides = useQuery({
    ...sessionSidesOptions(workspaceId, sessionId, { computerId }),
    staleTime: 0,
    retry: false,
  });
  const targets = new Map<string, string | null>();
  for (const child of tree.data ?? []) if (isLiveChild(child)) targets.set(child.id, null);
  for (const side of sides.data ?? [])
    if (!side.archived_at && side.state !== "stopped") targets.set(side.id, null);
  for (const row of waiting) targets.set(row.child_session_id || row.id, row.id);
  const failed = m.session_dialogs_stop_children_failed({}, { locale });
  const stop = useMutation({
    mutationFn: async () => {
      const results = await Promise.allSettled(
        [...targets].map(async ([id, subagent]) => {
          if (subagent) {
            await cancelSubagent(workspaceId, subagent, profile, "", computerId);
            return;
          }
          const result = await stopSession(
            workspaceId,
            id,
            profile,
            { wait: true, includeChildren: true },
            computerId
          );
          if (!result.verified || result.state !== "stopped") throw new Error(failed);
        })
      );
      if (results.some(result => result.status === "rejected")) throw new Error(failed);
    },
    onError: () => toast.error(failed),
    onSettled: async () => {
      await Promise.all([
        tree.refetch(),
        sides.refetch(),
        invalidateSessionMutationQueries(client, workspaceId, sessionId, computerId),
      ]);
    },
  });
  return {
    count: targets.size,
    loading: tree.isPending || sides.isPending,
    readError: tree.isError || sides.isError,
    reload: () => {
      void tree.refetch();
      void sides.refetch();
    },
    stopping: stop.isPending,
    stopAll: () => stop.mutate(),
  };
}
