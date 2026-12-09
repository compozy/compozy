import { useState } from "react";

import { toast } from "@compozy/ui";

import {
  useLoopExecutionDetail,
  useLoopExecutionResult,
  useLoopExecutions,
} from "../../../hooks/use-loop-executions";
import { useLoopNodeSessionAvailability } from "../../../hooks/use-loop-node-session-availability";
import type { SaveExecutionResultOutcome } from "../../../lib/loop-execution-result";
import { humanizeLoopNodeId } from "../../../lib/loop-node-labels";
import type { LoopExecution } from "../../../types";
import { LoopExecutionSheetView } from "./loop-execution-sheet-view";

export interface LoopExecutionTarget {
  nodeId: string;
  itemIndex: number;
  generation: number;
  /** Default execution selected when opening (e.g. `latest_execution_id`). */
  executionId?: string;
  /** Optional attempt number when opened from an individual attempt row. */
  attempt?: number;
}

export interface LoopExecutionSheetProps {
  workspaceId: string;
  runId: string;
  target: LoopExecutionTarget | null;
  nowMs: number;
  onOpenChange: (open: boolean) => void;
}

function sentenceCase(text: string): string {
  return text.length === 0 ? text : text.charAt(0).toUpperCase() + text.slice(1);
}

function buildTargetKey(target: LoopExecutionTarget | null): string {
  if (!target) return "";
  return `${target.nodeId}:${target.itemIndex}:${target.generation}:${target.executionId ?? ""}:${target.attempt ?? ""}`;
}

function matchesExecutionCell(execution: LoopExecution, target: LoopExecutionTarget): boolean {
  const sameItem =
    execution.item_index === null ||
    execution.item_index === undefined ||
    execution.item_index === target.itemIndex;
  const sameGeneration =
    execution.generation === null ||
    execution.generation === undefined ||
    execution.generation === target.generation;
  return sameItem && sameGeneration;
}

function filterCellExecutions(
  executions: readonly LoopExecution[],
  target: LoopExecutionTarget | null
): LoopExecution[] {
  if (!target) return [];
  return executions.filter(execution => matchesExecutionCell(execution, target));
}

function resolveRequestedExecutionId(
  target: LoopExecutionTarget | null,
  targetKey: string,
  selectionState: { targetKey: string; executionId: string | null },
  cellExecutions: readonly LoopExecution[]
): string | null {
  const userSelectedId = selectionState.targetKey === targetKey ? selectionState.executionId : null;
  if (userSelectedId) return userSelectedId;
  if (target?.executionId) return target.executionId;
  if (target?.attempt !== undefined) {
    const attemptMatch = cellExecutions.find(entry => entry.attempt === target.attempt);
    if (attemptMatch) return attemptMatch.id;
  }
  return cellExecutions[0]?.id ?? null;
}

function hasExecutionId(executions: readonly LoopExecution[], id: string | null): boolean {
  return id !== null && executions.some(entry => entry.id === id);
}

function mergeOffPageDetail(
  cellExecutions: readonly LoopExecution[],
  detail: LoopExecution | null,
  requestedId: string | null
): LoopExecution[] {
  if (!detail || !requestedId || detail.id !== requestedId) {
    return [...cellExecutions];
  }
  if (hasExecutionId(cellExecutions, detail.id)) {
    return [...cellExecutions];
  }
  return [detail, ...cellExecutions];
}

function resolveSelectedExecution(
  executions: readonly LoopExecution[],
  requestedId: string | null
): LoopExecution | null {
  if (requestedId) {
    const exact = executions.find(entry => entry.id === requestedId);
    if (exact) return exact;
  }
  return executions[0] ?? null;
}

function resolveCellTotal(
  cellExecutionsCount: number,
  mergedExecutionsCount: number,
  allLoadedCount: number,
  rawTotal: number
): number {
  if (cellExecutionsCount < allLoadedCount) {
    return mergedExecutionsCount;
  }
  return Math.max(rawTotal, mergedExecutionsCount);
}

function isExecutionSheetPending(
  open: boolean,
  listLoading: boolean,
  needsDetailFetch: boolean,
  detailLoading: boolean,
  hasDetail: boolean
): boolean {
  if (!open) return false;
  if (listLoading && !hasDetail) return true;
  return needsDetailFetch && detailLoading;
}

function notifyIncompleteSave(outcome: SaveExecutionResultOutcome): void {
  if (outcome.status !== "incomplete") return;
  toast.warning("Saved file is incomplete", {
    description: outcome.partialSaved
      ? `Stopped after ${outcome.bytesWritten} bytes: ${outcome.error}`
      : outcome.error,
  });
}

/** Connected S5 execution detail sheet for a Loop run step. */
export function LoopExecutionSheet({
  workspaceId,
  runId,
  target,
  nowMs,
  onOpenChange,
}: LoopExecutionSheetProps) {
  const open = target !== null;
  const targetKey = buildTargetKey(target);
  const [selectionState, setSelectionState] = useState<{
    targetKey: string;
    executionId: string | null;
  }>({ targetKey, executionId: null });

  const executionsRead = useLoopExecutions(workspaceId, runId, target?.nodeId ?? null, open);
  const cellExecutions = filterCellExecutions(executionsRead.executions, target);
  const requestedId = resolveRequestedExecutionId(
    target,
    targetKey,
    selectionState,
    cellExecutions
  );
  const needsDetailFetch =
    open && requestedId !== null && !hasExecutionId(cellExecutions, requestedId);

  const detailRead = useLoopExecutionDetail(workspaceId, runId, requestedId, needsDetailFetch);
  const executions = mergeOffPageDetail(cellExecutions, detailRead.detail, requestedId);
  const selected = resolveSelectedExecution(executions, requestedId);

  const sessionAvailability = useLoopNodeSessionAvailability(
    workspaceId,
    selected?.session_id ?? null,
    open
  );
  const resultRead = useLoopExecutionResult(
    workspaceId,
    runId,
    selected?.id ?? null,
    Boolean(selected?.has_result),
    open
  );

  return (
    <LoopExecutionSheetView
      executions={executions}
      hasMore={executionsRead.hasMore}
      isLoadingMore={executionsRead.isLoadingMore}
      listError={executionsRead.isError}
      listPending={isExecutionSheetPending(
        open,
        executionsRead.isLoading,
        needsDetailFetch,
        detailRead.isLoading,
        detailRead.detail !== null
      )}
      nowMs={nowMs}
      onLoadMore={executionsRead.loadMore}
      onOpenChange={onOpenChange}
      onRetryList={executionsRead.retry}
      onSelect={executionId => setSelectionState({ targetKey, executionId })}
      open={open}
      result={{
        text: resultRead.text,
        shownBytes: resultRead.shownBytes,
        totalBytes: resultRead.totalBytes,
        eof: resultRead.eof,
        isLoading: resultRead.isLoading,
        isLoadingNextPage: resultRead.isLoadingNextPage,
        isError: resultRead.isError,
        onLoadNextPage: resultRead.loadNextPage,
        onRetry: resultRead.retry,
        saveState: resultRead.saveState,
        onSaveToFile: fileName => {
          void resultRead.saveToFile(fileName).then(notifyIncompleteSave);
        },
        onCancelSave: resultRead.cancelSave,
      }}
      round={target?.generation ?? 1}
      selectedId={selected?.id ?? null}
      sessionGone={sessionAvailability === "pruned"}
      stepName={target ? sentenceCase(humanizeLoopNodeId(target.nodeId)) : ""}
      total={resolveCellTotal(
        cellExecutions.length,
        executions.length,
        executionsRead.executions.length,
        executionsRead.total
      )}
    />
  );
}
