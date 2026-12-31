import { useSelector, useStore } from "@xstate/store-react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { loopsKeys, useRequeueLoopNode } from "@/systems/loops";
import {
  acknowledgeAttentionNotifications,
  notificationKeys,
  type AttentionNotificationScope,
} from "@/systems/notifications";
import { sessionKeys } from "@/systems/session";

import { dashboardKeys } from "../lib/query-keys";
import type { HomeNeedsYouRetryTarget } from "../types";
import {
  createHomeAttentionActionsLogic,
  type HomeAttentionResolvedKind,
} from "./home-attention-actions-store";

export type { HomeAttentionResolvedKind } from "./home-attention-actions-store";

const homeAttentionActionsLogic = createHomeAttentionActionsLogic();

export interface HomeAttentionActions {
  resolvedById: Record<string, HomeAttentionResolvedKind>;
  acknowledgementPending: boolean;
  acknowledgementError: string | null;
  onAcknowledge: (id?: string) => void;
  /** Every Needs-you item id with a mutation in flight; each row stays disabled until it settles. */
  pendingIds: ReadonlySet<string>;
  onRetryNode: (itemId: string, target: HomeNeedsYouRetryTarget) => void;
}

/** Owns Home Needs-you mutations (acknowledgements and quarantined Loop node retries). */
export function useHomeAttentionActions(acknowledgement?: {
  snapshot?: string;
  scope?: AttentionNotificationScope;
}): HomeAttentionActions {
  const queryClient = useQueryClient();
  const acknowledgementMutation = useMutation({
    mutationFn: ({
      snapshot,
      scope,
      id,
    }: {
      snapshot: string;
      scope: AttentionNotificationScope;
      id?: string;
    }) => acknowledgeAttentionNotifications(scope, { snapshot, id }),
    onSettled: () => {
      // The session lists can take seconds, and no row of Needs you comes from them.
      void queryClient.invalidateQueries({ queryKey: sessionKeys.lists() });
      return Promise.all([
        queryClient.invalidateQueries({ queryKey: dashboardKeys.overviewRoot() }),
        queryClient.invalidateQueries({ queryKey: notificationKeys.attentionRoot() }),
      ]);
    },
  });
  const requeueLoopNode = useRequeueLoopNode();
  const store = useStore(homeAttentionActionsLogic);
  const operations = useSelector(store, snapshot => snapshot.context.operations);

  const pendingIds = new Set<string>();
  const resolvedById: Record<string, HomeAttentionResolvedKind> = {};
  for (const [id, operation] of Object.entries(operations)) {
    if (operation.status === "pending") pendingIds.add(id);
    if (operation.status === "resolved") resolvedById[id] = operation.resolved;
  }

  const refreshNeedsYou = () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: dashboardKeys.overviewRoot() }),
      queryClient.invalidateQueries({ queryKey: dashboardKeys.attentionNodesRoot() }),
      queryClient.invalidateQueries({ queryKey: loopsKeys.runsRoot() }),
      queryClient.invalidateQueries({ queryKey: loopsKeys.requestsRoot() }),
      queryClient.invalidateQueries({ queryKey: notificationKeys.attentionRoot() }),
    ]);

  return {
    resolvedById,
    pendingIds,
    acknowledgementPending: acknowledgementMutation.isPending,
    acknowledgementError: acknowledgementMutation.error?.message ?? null,
    onAcknowledge: id => {
      if (!acknowledgement?.snapshot || !acknowledgement.scope || acknowledgementMutation.isPending)
        return;
      acknowledgementMutation.mutate({
        snapshot: acknowledgement.snapshot,
        scope: acknowledgement.scope,
        id,
      });
    },
    onRetryNode: (itemId, target) =>
      store.trigger.retryRequested({
        id: itemId,
        execute: () =>
          requeueLoopNode.mutateAsync({
            workspaceId: target.workspaceId,
            runId: target.runId,
            nodeId: target.nodeId,
            data: { item_index: target.itemIndex },
          }),
        refresh: refreshNeedsYou,
      }),
  };
}
