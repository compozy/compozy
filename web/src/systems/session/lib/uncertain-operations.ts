import { queryOptions, type QueryClient } from "@tanstack/react-query";
import {
  fetchUncertainOperations,
  type ExternalOperation,
  type OperationScope,
} from "../adapters/uncertain-operations-api";
import { sessionKeys } from "./query-keys";
import { SESSION_LIVE_REFETCH_INTERVAL_MS } from "./session-stream-liveness";

export function uncertainOperationsOptions(scope: OperationScope) {
  return queryOptions({
    queryKey: sessionKeys
      .forComputer(scope.computerId)
      .uncertainOperations(scope.profile, scope.instanceId),
    queryFn: ({ signal }) => fetchUncertainOperations(scope, signal),
    enabled: Boolean(scope.instanceId && scope.profile),
    retry: false,
    refetchInterval: SESSION_LIVE_REFETCH_INTERVAL_MS,
  });
}

export function unresolvedOperations(rows: ExternalOperation[], instanceId: string) {
  const unique = new Map<string, ExternalOperation>();
  for (const row of rows) {
    if (row.state === "uncertain" && row.instance_id === instanceId && row.id)
      unique.set(row.id, row);
  }
  return Array.from(unique.values());
}

// The answer closes the operation and its linked approval atomically. A rotated
// session can also display the receipt, so refresh each copy on this computer.
export async function removeResolvedOperation(
  client: QueryClient,
  scope: OperationScope,
  item: ExternalOperation
) {
  const { queryKey } = uncertainOperationsOptions(scope);
  await client.cancelQueries({ queryKey, exact: true });
  client.setQueryData(
    queryKey,
    previous =>
      previous && {
        ...previous,
        operations: previous.operations.filter(row => row.id !== item.id),
      }
  );
  const approvalId = item.approval_id;
  if (!approvalId) return;
  const keys = sessionKeys.forComputer(scope.computerId);
  void client.invalidateQueries({
    queryKey: keys.all,
    predicate: ({ queryKey: key }) => keys.matchesApproval(key, scope.profile, approvalId),
  });
}
