import { useLoopRunOwner } from "./use-loop-run-owner";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import {
  bulkAmendLoopNodes,
  bulkCancelLoopNodes,
  bulkRequeueLoopNodes,
  cancelLoopNode,
  pauseLoopNode,
  requeueLoopNode,
  resumeLoopNode,
} from "../adapters/loops-api";
import { LOOP_AGGREGATE_KEY, loopsKeys } from "../lib/query-keys";
import type {
  LoopBulkNodeAmendRequest,
  LoopBulkNodeReasonRequest,
  LoopNodeMutationRequest,
  LoopNodePauseRequest,
  LoopNodeResumeRequest,
} from "../types";

/**
 * Node lifecycle mutations (US-019 / US-024). Every verb reconciles through the
 * canonical keys the owner rereads: the run detail (which carries
 * `node_controls[]` and `waits[]`), the workspace runs lists, and every node
 * inventory view — a pause moves a node out of `retrying` and into no view at
 * all, so a partial invalidation would leave a stale row behind.
 *
 * No optimistic update: the daemon owns the transition, and it can legitimately
 * answer "already in that state" or refuse outright. Painting the new state
 * before it commits is exactly the untruthful UI SD-007 forbids.
 */

type QueryClient = ReturnType<typeof useQueryClient>;

interface LoopNodeParams {
  workspaceId: string;
  runId: string;
  nodeId: string;
}

interface PauseNodeParams extends LoopNodeParams {
  data: LoopNodePauseRequest;
}

interface ResumeNodeParams extends LoopNodeParams {
  data: LoopNodeResumeRequest;
}

interface NodeMutationParams extends LoopNodeParams {
  data?: LoopNodeMutationRequest;
}

interface BulkReasonParams {
  workspaceId: string;
  runId: string;
  data: LoopBulkNodeReasonRequest;
}

interface BulkAmendParams {
  workspaceId: string;
  runId: string;
  data: LoopBulkNodeAmendRequest;
}

function invalidateNodeLifecycle(
  queryClient: QueryClient,
  workspaceId: string,
  runId: string
): Promise<unknown> {
  return Promise.all([
    queryClient.invalidateQueries({ queryKey: loopsKeys.runDetail(workspaceId, runId) }),
    queryClient.invalidateQueries({ queryKey: loopsKeys.runReads(workspaceId, runId) }),
    queryClient.invalidateQueries({ queryKey: loopsKeys.runsByWorkspace(workspaceId) }),
    queryClient.invalidateQueries({ queryKey: loopsKeys.runsByWorkspace(LOOP_AGGREGATE_KEY) }),
    queryClient.invalidateQueries({
      queryKey: loopsKeys.nodeInventoryByWorkspace(workspaceId),
    }),
  ]);
}

export function usePauseLoopNode() {
  const queryClient = useQueryClient();
  const resolveOwner = useLoopRunOwner();
  return useMutation({
    mutationFn: async ({ workspaceId, runId, nodeId, data }: PauseNodeParams) =>
      pauseLoopNode(
        { workspaceId, runId, nodeId },
        data,
        undefined,
        await resolveOwner(workspaceId, runId)
      ),
    onSettled: (_result, _error, { workspaceId, runId }) =>
      invalidateNodeLifecycle(queryClient, workspaceId, runId),
  });
}

export function useResumeLoopNode() {
  const queryClient = useQueryClient();
  const resolveOwner = useLoopRunOwner();
  return useMutation({
    mutationFn: async ({ workspaceId, runId, nodeId, data }: ResumeNodeParams) =>
      resumeLoopNode(
        { workspaceId, runId, nodeId },
        data,
        undefined,
        await resolveOwner(workspaceId, runId)
      ),
    onSettled: (_result, _error, { workspaceId, runId }) =>
      invalidateNodeLifecycle(queryClient, workspaceId, runId),
  });
}

export function useCancelLoopNode() {
  const queryClient = useQueryClient();
  const resolveOwner = useLoopRunOwner();
  return useMutation({
    mutationFn: async ({ workspaceId, runId, nodeId, data }: NodeMutationParams) =>
      cancelLoopNode(
        { workspaceId, runId, nodeId },
        data,
        undefined,
        await resolveOwner(workspaceId, runId)
      ),
    onSettled: (_result, _error, { workspaceId, runId }) =>
      invalidateNodeLifecycle(queryClient, workspaceId, runId),
  });
}

export function useRequeueLoopNode() {
  const queryClient = useQueryClient();
  const resolveOwner = useLoopRunOwner();
  return useMutation({
    mutationFn: async ({ workspaceId, runId, nodeId, data }: NodeMutationParams) =>
      requeueLoopNode(
        { workspaceId, runId, nodeId },
        data,
        undefined,
        await resolveOwner(workspaceId, runId)
      ),
    onSettled: (_result, _error, { workspaceId, runId }) =>
      invalidateNodeLifecycle(queryClient, workspaceId, runId),
  });
}

export function useBulkRequeueLoopNodes() {
  const queryClient = useQueryClient();
  const resolveOwner = useLoopRunOwner();
  return useMutation({
    mutationFn: async ({ workspaceId, runId, data }: BulkReasonParams) =>
      bulkRequeueLoopNodes(
        { workspaceId, runId },
        data,
        undefined,
        await resolveOwner(workspaceId, runId)
      ),
    onSettled: (_result, _error, { workspaceId, runId }) =>
      invalidateNodeLifecycle(queryClient, workspaceId, runId),
  });
}

export function useBulkCancelLoopNodes() {
  const queryClient = useQueryClient();
  const resolveOwner = useLoopRunOwner();
  return useMutation({
    mutationFn: async ({ workspaceId, runId, data }: BulkReasonParams) =>
      bulkCancelLoopNodes(
        { workspaceId, runId },
        data,
        undefined,
        await resolveOwner(workspaceId, runId)
      ),
    onSettled: (_result, _error, { workspaceId, runId }) =>
      invalidateNodeLifecycle(queryClient, workspaceId, runId),
  });
}

export function useBulkAmendLoopNodes() {
  const queryClient = useQueryClient();
  const resolveOwner = useLoopRunOwner();
  return useMutation({
    mutationFn: async ({ workspaceId, runId, data }: BulkAmendParams) =>
      bulkAmendLoopNodes(
        { workspaceId, runId },
        data,
        undefined,
        await resolveOwner(workspaceId, runId)
      ),
    onSettled: (_result, _error, { workspaceId, runId }) =>
      invalidateNodeLifecycle(queryClient, workspaceId, runId),
  });
}
