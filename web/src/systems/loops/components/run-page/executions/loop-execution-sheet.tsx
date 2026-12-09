import { useState } from "react";

import { toast } from "@compozy/ui";

import {
  useLoopExecutionDetail,
  useLoopExecutionResult,
  useLoopExecutions,
} from "../../../hooks/use-loop-executions";
import { useLoopNodeSessionAvailability } from "../../../hooks/use-loop-node-session-availability";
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

/** Connected S5 execution detail sheet for a Loop run step. */
export function LoopExecutionSheet({
  workspaceId,
  runId,
  target,
  nowMs,
  onOpenChange,
}: LoopExecutionSheetProps) {
  const open = target !== null;
  const targetKey = target
    ? `${target.nodeId}:${target.itemIndex}:${target.generation}:${target.executionId ?? ""}:${target.attempt ?? ""}`
    : "";
  const [selectionState, setSelectionState] = useState<{
    targetKey: string;
    executionId: string | null;
  }>({ targetKey, executionId: null });

  const executionsRead = useLoopExecutions(workspaceId, runId, target?.nodeId ?? null, open);
  const filteredExecutions = executionsRead.executions.filter(
    execution =>
      target === null ||
      ((execution.item_index === null || execution.item_index === target.itemIndex) &&
        (execution.generation === null || execution.generation === target.generation))
  );
  const visibleExecutions: LoopExecution[] =
    filteredExecutions.length > 0 ? filteredExecutions : executionsRead.executions;

  const userSelectedId = selectionState.targetKey === targetKey ? selectionState.executionId : null;
  const attemptMatch =
    target?.attempt !== undefined
      ? visibleExecutions.find(entry => entry.attempt === target.attempt)?.id
      : undefined;
  const initialId =
    userSelectedId ?? attemptMatch ?? target?.executionId ?? visibleExecutions[0]?.id ?? null;

  // Fetch the individual execution if `initialId` is outside the first loaded page.
  const inLoadedList =
    initialId !== null && visibleExecutions.some(entry => entry.id === initialId);
  const detailRead = useLoopExecutionDetail(
    workspaceId,
    runId,
    initialId,
    open && Boolean(initialId) && !inLoadedList
  );

  const executions =
    !inLoadedList && detailRead.detail
      ? [detailRead.detail, ...visibleExecutions]
      : visibleExecutions;
  const selected =
    (initialId ? executions.find(entry => entry.id === initialId) : undefined) ??
    executions[0] ??
    null;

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

  const handleSaveToFile = (fileName: string) => {
    void resultRead.saveToFile(fileName).then(outcome => {
      if (outcome.status === "incomplete") {
        toast.warning("Saved file is incomplete", {
          description: outcome.partialSaved
            ? `Stopped after ${outcome.bytesWritten} bytes: ${outcome.error}`
            : outcome.error,
        });
      }
    });
  };

  return (
    <LoopExecutionSheetView
      executions={executions}
      hasMore={executionsRead.hasMore}
      isLoadingMore={executionsRead.isLoadingMore}
      listError={executionsRead.isError}
      listPending={open && executionsRead.isLoading && !detailRead.detail}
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
        onSaveToFile: handleSaveToFile,
        onCancelSave: resultRead.cancelSave,
      }}
      round={target?.generation ?? 1}
      selectedId={selected?.id ?? null}
      sessionGone={sessionAvailability === "pruned"}
      stepName={target ? sentenceCase(humanizeLoopNodeId(target.nodeId)) : ""}
      total={
        filteredExecutions.length > 0 &&
        filteredExecutions.length < executionsRead.executions.length
          ? filteredExecutions.length
          : executionsRead.total
      }
    />
  );
}
