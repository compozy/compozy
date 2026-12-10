import { useState } from "react";

import {
  buildExecutionTargetKey,
  filterConfirmedCellExecutions,
  resolveConfirmedExecutionState,
  resolveRequestedExecutionId,
  shouldFetchExecutionDetail,
  type ConfirmedExecutionResolution,
  type ExecutionSelectionState,
  type LoopExecutionTarget,
} from "../lib/loop-execution-selection";
import {
  useLoopExecutionDetail,
  useLoopExecutionResult,
  useLoopExecutions,
  type LoopExecutionResultRead,
} from "./use-loop-executions";
import { useLoopNodeSessionAvailability } from "./use-loop-node-session-availability";

export type { LoopExecutionTarget } from "../lib/loop-execution-selection";

export interface ConfirmedLoopExecutionModel extends ConfirmedExecutionResolution {
  open: boolean;
  hasMore: boolean;
  isLoadingMore: boolean;
  listError: boolean;
  sessionGone: boolean;
  result: LoopExecutionResultRead;
  onLoadMore: () => void;
  onRetryList: () => void;
  onRetryDetail: () => void;
  onSelect: (executionId: string) => void;
}

/**
 * Coordinates attempt selection, strict cell-coordinate confirmation, detail loading,
 * session availability, and byte-paged result reading for one Loop step cell.
 */
export function useConfirmedLoopExecution(
  workspaceId: string,
  runId: string,
  target: LoopExecutionTarget | null
): ConfirmedLoopExecutionModel {
  const open = target !== null;
  const targetKey = buildExecutionTargetKey(target);
  const [selectionState, setSelectionState] = useState<ExecutionSelectionState>({
    targetKey,
    executionId: null,
  });

  const executionsRead = useLoopExecutions(workspaceId, runId, target?.nodeId ?? null, open);
  const cellExecutions = filterConfirmedCellExecutions(executionsRead.executions, target);
  const requestedId = resolveRequestedExecutionId(
    target,
    targetKey,
    selectionState,
    cellExecutions,
    executionsRead.executions
  );
  const needsDetailFetch = shouldFetchExecutionDetail(open, executionsRead.executions, requestedId);
  const detailRead = useLoopExecutionDetail(workspaceId, runId, requestedId, needsDetailFetch);
  const resolved = resolveConfirmedExecutionState({
    open,
    target,
    rawExecutions: executionsRead.executions,
    cellExecutions,
    rawTotal: executionsRead.total,
    listLoading: executionsRead.isLoading,
    requestedId,
    needsDetailFetch,
    detail: detailRead.detail,
    detailLoading: detailRead.isLoading,
    detailError: detailRead.isError,
  });

  const sessionAvailability = useLoopNodeSessionAvailability(
    workspaceId,
    resolved.confirmedSessionId,
    resolved.confirmedOpen
  );
  const result = useLoopExecutionResult(
    workspaceId,
    runId,
    resolved.confirmedId,
    resolved.confirmedHasResult,
    resolved.confirmedOpen
  );

  return {
    ...resolved,
    open,
    hasMore: executionsRead.hasMore,
    isLoadingMore: executionsRead.isLoadingMore,
    listError: executionsRead.isError,
    sessionGone: sessionAvailability === "pruned",
    result,
    onLoadMore: executionsRead.loadMore,
    onRetryList: executionsRead.retry,
    onRetryDetail: detailRead.retry,
    onSelect: executionId => setSelectionState({ targetKey, executionId }),
  };
}
