import { useLoopRunOwner } from "./use-loop-run-owner";
import { loopDefinitionProfile } from "./use-loops";
import { useProfileReadScope } from "@/systems/profiles";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import {
  approveLoopRun,
  cancelLoopRun,
  createLoop,
  deleteLoop,
  patchLoop,
  pauseLoopRun,
  putLoopAnnotations,
  putLoopConfig,
  resumeLoopRun,
  runLoop,
  validateLoop,
} from "../adapters/loops-api";
import { LOOP_AGGREGATE_KEY, loopsKeys } from "../lib/query-keys";
import type {
  ApproveLoopRunRequest,
  CreateLoopRequest,
  LoopAnnotationsUpdateRequest,
  LoopConfigUpdateRequest,
  PatchLoopRequest,
  RunLoopRequest,
  ValidateLoopRequest,
} from "../types";

type QueryClient = ReturnType<typeof useQueryClient>;

interface WorkspaceParams {
  workspaceId: string;
}

interface LoopNameParams extends WorkspaceParams {
  name: string;
}

interface LoopRunParams extends WorkspaceParams {
  runId: string;
}

interface CreateLoopParams extends WorkspaceParams {
  data: CreateLoopRequest;
}

interface PatchLoopParams extends LoopNameParams {
  data: PatchLoopRequest;
}

interface RunLoopParams extends LoopNameParams {
  data: RunLoopRequest;
  dry?: boolean;
  /** The profile the run is started as, and therefore the one that owns it. */
  profile: string;
}

interface ValidateLoopParams extends LoopNameParams {
  data: ValidateLoopRequest;
}

interface PutLoopConfigParams extends LoopNameParams {
  data: LoopConfigUpdateRequest;
}

interface PutLoopAnnotationsParams extends LoopNameParams {
  data: LoopAnnotationsUpdateRequest;
}

interface ApproveLoopRunParams extends LoopRunParams {
  data: ApproveLoopRunRequest;
}

/** Invalidate the catalog + (optionally) a single loop's detail/config/annotations. */
function invalidateLoopDefinitionQueries(
  queryClient: QueryClient,
  workspaceId: string,
  name?: string
) {
  const pending = [
    queryClient.invalidateQueries({ queryKey: loopsKeys.catalogByWorkspace(workspaceId) }),
    queryClient.invalidateQueries({ queryKey: loopsKeys.catalogByWorkspace(LOOP_AGGREGATE_KEY) }),
  ];
  if (name) {
    pending.push(queryClient.invalidateQueries({ queryKey: loopsKeys.detail(workspaceId, name) }));
    pending.push(queryClient.invalidateQueries({ queryKey: loopsKeys.config(workspaceId, name) }));
    pending.push(
      queryClient.invalidateQueries({ queryKey: loopsKeys.annotations(workspaceId, name) })
    );
  }
  return Promise.all(pending);
}

/**
 * Invalidate this workspace's runs lists + (optionally) a single run's detail.
 * The node inventories join this set because a run-level pause, resume, cancel,
 * or cancel moves every one of that run's nodes between inventory views.
 */
function invalidateLoopRunQueries(queryClient: QueryClient, workspaceId: string, runId?: string) {
  const pending = [
    queryClient.invalidateQueries({ queryKey: loopsKeys.catalogByWorkspace(workspaceId) }),
    queryClient.invalidateQueries({ queryKey: loopsKeys.catalogByWorkspace(LOOP_AGGREGATE_KEY) }),
    queryClient.invalidateQueries({ queryKey: loopsKeys.runsByWorkspace(workspaceId) }),
    queryClient.invalidateQueries({ queryKey: loopsKeys.runsByWorkspace(LOOP_AGGREGATE_KEY) }),
    queryClient.invalidateQueries({ queryKey: loopsKeys.nodeInventoryByWorkspace(workspaceId) }),
  ];
  if (runId) {
    pending.push(
      queryClient.invalidateQueries({ queryKey: loopsKeys.runDetail(workspaceId, runId) })
    );
  }
  return Promise.all(pending);
}

export function useCreateLoop() {
  const queryClient = useQueryClient();
  const scope = loopDefinitionProfile(useProfileReadScope());
  return useMutation({
    mutationFn: ({ workspaceId, data }: CreateLoopParams) =>
      createLoop(workspaceId, data, undefined, scope),
    onSettled: (result, _error, { workspaceId, data }) =>
      invalidateLoopDefinitionQueries(
        queryClient,
        workspaceId,
        result?.name ?? data.fork_from_name
      ),
  });
}

export function usePatchLoop() {
  const queryClient = useQueryClient();
  const scope = loopDefinitionProfile(useProfileReadScope());
  return useMutation({
    mutationFn: ({ workspaceId, name, data }: PatchLoopParams) =>
      patchLoop(workspaceId, name, data, undefined, scope),
    onSettled: (_result, _error, { workspaceId, name }) =>
      invalidateLoopDefinitionQueries(queryClient, workspaceId, name),
  });
}

export function useDeleteLoop() {
  const queryClient = useQueryClient();
  const scope = loopDefinitionProfile(useProfileReadScope());
  return useMutation({
    mutationFn: ({ workspaceId, name }: LoopNameParams) =>
      deleteLoop(workspaceId, name, undefined, scope),
    onSuccess: (_result, { workspaceId, name }) => {
      queryClient.removeQueries({ queryKey: loopsKeys.detail(workspaceId, name) });
      queryClient.removeQueries({ queryKey: loopsKeys.config(workspaceId, name) });
      queryClient.removeQueries({ queryKey: loopsKeys.annotations(workspaceId, name) });
      return Promise.all([
        queryClient.invalidateQueries({ queryKey: loopsKeys.catalogByWorkspace(workspaceId) }),
        queryClient.invalidateQueries({
          queryKey: loopsKeys.catalogByWorkspace(LOOP_AGGREGATE_KEY),
        }),
      ]);
    },
  });
}

export function useValidateLoop() {
  const scope = loopDefinitionProfile(useProfileReadScope());
  return useMutation({
    mutationFn: ({ workspaceId, name, data }: ValidateLoopParams) =>
      validateLoop(workspaceId, name, data, undefined, scope),
  });
}

export function useRunLoop() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ workspaceId, name, data, dry, profile }: RunLoopParams) =>
      runLoop(workspaceId, name, data, { dry, profile }),
    onSettled: (_result, _error, { workspaceId, dry }) => {
      // A dry run creates no durable state, so it never invalidates run caches.
      if (dry) {
        return undefined;
      }
      return invalidateLoopRunQueries(queryClient, workspaceId);
    },
  });
}

export function usePutLoopConfig() {
  const queryClient = useQueryClient();
  const scope = loopDefinitionProfile(useProfileReadScope());
  return useMutation({
    mutationFn: ({ workspaceId, name, data }: PutLoopConfigParams) =>
      putLoopConfig(workspaceId, name, data, undefined, scope),
    onSettled: (_result, _error, { workspaceId, name }) =>
      queryClient.invalidateQueries({ queryKey: loopsKeys.config(workspaceId, name) }),
  });
}

export function usePutLoopAnnotations() {
  const queryClient = useQueryClient();
  const scope = loopDefinitionProfile(useProfileReadScope());
  return useMutation({
    mutationFn: ({ workspaceId, name, data }: PutLoopAnnotationsParams) =>
      putLoopAnnotations(workspaceId, name, data, undefined, scope),
    onSettled: (_result, _error, { workspaceId, name }) =>
      queryClient.invalidateQueries({ queryKey: loopsKeys.annotations(workspaceId, name) }),
  });
}

export function usePauseLoopRun() {
  const queryClient = useQueryClient();
  const resolveOwner = useLoopRunOwner();
  return useMutation({
    mutationFn: async ({ workspaceId, runId }: LoopRunParams) =>
      pauseLoopRun(workspaceId, runId, undefined, await resolveOwner(workspaceId, runId)),
    onSettled: (_result, _error, { workspaceId, runId }) =>
      invalidateLoopRunQueries(queryClient, workspaceId, runId),
  });
}

export function useResumeLoopRun() {
  const queryClient = useQueryClient();
  const resolveOwner = useLoopRunOwner();
  return useMutation({
    mutationFn: async ({ workspaceId, runId }: LoopRunParams) =>
      resumeLoopRun(workspaceId, runId, undefined, await resolveOwner(workspaceId, runId)),
    onSettled: (_result, _error, { workspaceId, runId }) =>
      invalidateLoopRunQueries(queryClient, workspaceId, runId),
  });
}

export function useCancelLoopRun() {
  const queryClient = useQueryClient();
  const resolveOwner = useLoopRunOwner();
  return useMutation({
    mutationFn: async ({ workspaceId, runId }: LoopRunParams) =>
      cancelLoopRun(workspaceId, runId, undefined, await resolveOwner(workspaceId, runId)),
    onSettled: (_result, _error, { workspaceId, runId }) =>
      invalidateLoopRunQueries(queryClient, workspaceId, runId),
  });
}

export function useApproveLoopRun() {
  const queryClient = useQueryClient();
  const resolveOwner = useLoopRunOwner();
  return useMutation({
    mutationFn: async ({ workspaceId, runId, data }: ApproveLoopRunParams) =>
      approveLoopRun(workspaceId, runId, data, undefined, await resolveOwner(workspaceId, runId)),
    onSettled: (_result, _error, { workspaceId, runId }) =>
      invalidateLoopRunQueries(queryClient, workspaceId, runId),
  });
}
