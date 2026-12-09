import type { ProfileScopeParams } from "@/systems/profiles";
import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";

import {
  getLoopExecution,
  listLoopExecutions,
  readLoopExecutionResult,
} from "../adapters/loop-executions-api";
import { loopsKeys } from "./query-keys";
import type { LoopExecutionStableFilter } from "../types";

const EXECUTION_STALE_TIME = 5_000;
const EXECUTION_RESULT_STALE_TIME = 15_000;
const EXECUTIONS_PAGE_LIMIT = 50;
export const EXECUTION_RESULT_PAGE_LIMIT = 64 * 1024;

/** Cursor-paged attempt list for one Loop run (optionally narrowed to a node). */
export function loopExecutionsOptions(
  workspaceId: string,
  runId: string,
  filters: LoopExecutionStableFilter = {},
  enabled = true,
  scope: ProfileScopeParams = { profile: "default" }
) {
  const normalizedFilters = { ...filters, limit: filters.limit ?? EXECUTIONS_PAGE_LIMIT };
  return infiniteQueryOptions({
    queryKey: [...loopsKeys.runExecutions(workspaceId, runId, normalizedFilters), scope],
    queryFn: ({ pageParam, signal }) =>
      listLoopExecutions(
        workspaceId,
        runId,
        { ...normalizedFilters, cursor: pageParam },
        signal,
        scope
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: page => (page.page.has_more ? page.page.next_cursor || undefined : undefined),
    staleTime: EXECUTION_STALE_TIME,
    enabled: Boolean(workspaceId) && Boolean(runId) && enabled,
  });
}

/** Detailed execution metadata for one attempt. */
export function loopExecutionDetailOptions(
  workspaceId: string,
  runId: string,
  executionId: string,
  enabled = true,
  scope: ProfileScopeParams = { profile: "default" }
) {
  return queryOptions({
    queryKey: [...loopsKeys.runExecutionDetail(workspaceId, runId, executionId), scope],
    queryFn: ({ signal }) => getLoopExecution({ workspaceId, runId, executionId }, signal, scope),
    staleTime: EXECUTION_STALE_TIME,
    enabled: Boolean(workspaceId) && Boolean(runId) && Boolean(executionId) && enabled,
  });
}

/** Exact byte-paged result read (64 KiB pages) for one Loop execution. */
export function loopExecutionResultOptions(
  workspaceId: string,
  runId: string,
  executionId: string,
  enabled = true,
  scope: ProfileScopeParams = { profile: "default" }
) {
  return infiniteQueryOptions({
    queryKey: [...loopsKeys.runExecutionResult(workspaceId, runId, executionId), scope],
    queryFn: ({ pageParam, signal }) =>
      readLoopExecutionResult(
        { workspaceId, runId, executionId },
        { offset: pageParam, limit: EXECUTION_RESULT_PAGE_LIMIT },
        signal,
        scope
      ),
    initialPageParam: 0,
    getNextPageParam: page => (page.eof ? undefined : page.next_offset),
    staleTime: EXECUTION_RESULT_STALE_TIME,
    refetchOnWindowFocus: false,
    enabled: Boolean(workspaceId) && Boolean(runId) && Boolean(executionId) && enabled,
  });
}
