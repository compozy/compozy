import type { LoopExecution } from "../types";

export interface LoopExecutionTarget {
  nodeId: string;
  itemIndex: number;
  generation: number;
  /** Default execution selected when opening (e.g. `latest_execution_id`). */
  executionId?: string;
  /** Optional attempt number when opened from an individual attempt row. */
  attempt?: number;
}

export type ExecutionCellMatch = "confirmed" | "unconfirmed" | "mismatch";

export interface ExecutionSelectionState {
  targetKey: string;
  executionId: string | null;
}

export interface ConfirmedExecutionResolutionInput {
  open: boolean;
  target: LoopExecutionTarget | null;
  rawExecutions: readonly LoopExecution[];
  cellExecutions: readonly LoopExecution[];
  rawTotal: number;
  listLoading: boolean;
  requestedId: string | null;
  needsDetailFetch: boolean;
  detail: LoopExecution | null;
  detailLoading: boolean;
  detailError: boolean;
}

export interface ConfirmedExecutionResolution {
  executions: LoopExecution[];
  confirmed: LoopExecution | null;
  confirmedId: string | null;
  confirmedHasResult: boolean;
  confirmedSessionId: string | null;
  confirmedOpen: boolean;
  selectedId: string | null;
  round: number;
  total: number;
  listPending: boolean;
  detailPending: boolean;
  detailError: boolean;
  detailUnconfirmed: boolean;
}

export function buildExecutionTargetKey(target: LoopExecutionTarget | null): string {
  if (!target) return "";
  return `${target.nodeId}:${target.itemIndex}:${target.generation}:${target.executionId ?? ""}:${target.attempt ?? ""}`;
}

/**
 * Classifies one execution record against a requested `(nodeId, itemIndex, generation)` cell.
 *
 * All three coordinates must be present and match explicitly for `"confirmed"`. Historical
 * terminal rows or coordinator rows that lack coordinates return `"unconfirmed"` so the sheet
 * refuses to load or download an unverified result under this step's name.
 */
export function classifyExecutionCell(
  execution: LoopExecution,
  target: LoopExecutionTarget
): ExecutionCellMatch {
  const hasNodeId = typeof execution.node_id === "string" && execution.node_id.length > 0;
  const hasItemIndex =
    typeof execution.item_index === "number" && Number.isFinite(execution.item_index);
  const hasGeneration =
    typeof execution.generation === "number" && Number.isFinite(execution.generation);

  if (
    (hasNodeId && execution.node_id !== target.nodeId) ||
    (hasItemIndex && execution.item_index !== target.itemIndex) ||
    (hasGeneration && execution.generation !== target.generation)
  ) {
    return "mismatch";
  }
  if (!hasNodeId || !hasItemIndex || !hasGeneration) {
    return "unconfirmed";
  }
  return "confirmed";
}

export function matchesExecutionCell(
  execution: LoopExecution,
  target: LoopExecutionTarget
): boolean {
  return classifyExecutionCell(execution, target) === "confirmed";
}

export function filterConfirmedCellExecutions(
  executions: readonly LoopExecution[],
  target: LoopExecutionTarget | null
): LoopExecution[] {
  if (!target) return [];
  return executions.filter(execution => matchesExecutionCell(execution, target));
}

function findExecutionById(
  executions: readonly LoopExecution[],
  id: string | null
): LoopExecution | null {
  if (id === null) return null;
  return executions.find(entry => entry.id === id) ?? null;
}

export function resolveRequestedExecutionId(
  target: LoopExecutionTarget | null,
  targetKey: string,
  selectionState: ExecutionSelectionState,
  cellExecutions: readonly LoopExecution[],
  rawExecutions: readonly LoopExecution[] = cellExecutions
): string | null {
  const userSelectedId = selectionState.targetKey === targetKey ? selectionState.executionId : null;
  if (userSelectedId) return userSelectedId;
  if (target?.executionId) return target.executionId;
  if (target && target.attempt !== undefined) {
    const attemptMatch = cellExecutions.find(entry => entry.attempt === target.attempt);
    if (attemptMatch) return attemptMatch.id;
    const unconfirmedAttemptMatch = rawExecutions.find(
      entry =>
        entry.attempt === target.attempt && classifyExecutionCell(entry, target) === "unconfirmed"
    );
    if (unconfirmedAttemptMatch) return unconfirmedAttemptMatch.id;
  }
  return cellExecutions[0]?.id ?? null;
}

export function shouldFetchExecutionDetail(
  open: boolean,
  rawExecutions: readonly LoopExecution[],
  requestedId: string | null
): boolean {
  return open && requestedId !== null && findExecutionById(rawExecutions, requestedId) === null;
}

function mergeConfirmedExecution(
  cellExecutions: readonly LoopExecution[],
  confirmed: LoopExecution | null
): LoopExecution[] {
  if (!confirmed || findExecutionById(cellExecutions, confirmed.id) !== null) {
    return [...cellExecutions];
  }
  return [confirmed, ...cellExecutions];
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

function resolveCandidateExecution(
  target: LoopExecutionTarget | null,
  rawExecutions: readonly LoopExecution[],
  cellExecutions: readonly LoopExecution[],
  requestedId: string | null,
  detail: LoopExecution | null
): LoopExecution | null {
  if (!target) return null;
  if (requestedId !== null) {
    const fromList = findExecutionById(rawExecutions, requestedId);
    if (fromList) return fromList;
    return detail && detail.id === requestedId ? detail : null;
  }
  return cellExecutions[0] ?? null;
}

function isDetailUnconfirmed(
  target: LoopExecutionTarget | null,
  candidateMatch: ExecutionCellMatch | null,
  confirmed: LoopExecution | null,
  detailPending: boolean,
  detailError: boolean,
  requestedId: string | null,
  rawExecutions: readonly LoopExecution[]
): boolean {
  if (!target || confirmed !== null || detailPending || detailError) {
    return false;
  }
  if (candidateMatch === "unconfirmed") {
    return true;
  }
  return (
    requestedId === null &&
    rawExecutions.some(entry => classifyExecutionCell(entry, target) === "unconfirmed")
  );
}

export function resolveConfirmedExecutionState(
  input: ConfirmedExecutionResolutionInput
): ConfirmedExecutionResolution {
  const candidate = resolveCandidateExecution(
    input.target,
    input.rawExecutions,
    input.cellExecutions,
    input.requestedId,
    input.detail
  );
  const candidateMatch =
    candidate && input.target ? classifyExecutionCell(candidate, input.target) : null;
  const confirmed = candidateMatch === "confirmed" ? candidate : null;
  const executions = mergeConfirmedExecution(input.cellExecutions, confirmed);
  const detailPending = input.needsDetailFetch && input.detailLoading && confirmed === null;
  const detailError = input.needsDetailFetch && input.detailError && confirmed === null;
  const detailUnconfirmed = isDetailUnconfirmed(
    input.target,
    candidateMatch,
    confirmed,
    detailPending,
    detailError,
    input.requestedId,
    input.rawExecutions
  );
  const hasDetailState = confirmed !== null || detailError || detailPending || detailUnconfirmed;

  return {
    executions,
    confirmed,
    confirmedId: confirmed?.id ?? null,
    confirmedHasResult: Boolean(confirmed?.has_result),
    confirmedSessionId: confirmed?.session_id ?? null,
    confirmedOpen: input.open && confirmed !== null,
    selectedId: input.requestedId ?? confirmed?.id ?? null,
    round: input.target?.generation ?? 1,
    total: resolveCellTotal(
      input.cellExecutions.length,
      executions.length,
      input.rawExecutions.length,
      input.rawTotal
    ),
    listPending: input.open && input.listLoading && !hasDetailState,
    detailPending,
    detailError,
    detailUnconfirmed,
  };
}
