import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SubagentView } from "../components/subagents/types";
import { subagentSessionRowKey } from "../lib/subagent-navigation";
import { useSessionListShownRowKeys } from "./use-session-list-shown-rows";
import { useSubagentTarget, type SubagentTargetOf } from "./use-subagent-target";

/**
 * The subagents that a parent's branch lists. It leaves out a subagent that the list already shows
 * as a session row: one that the thread shows outside its fold (`shownRowKeys`), or one in the
 * section of the computer that runs it. The subagent comes back when that row leaves the screen.
 */
export function useSubagentBranchRows({
  subagents,
  workspaceId,
  computerId,
  shownRowKeys,
}: {
  subagents: readonly SubagentView[];
  workspaceId: string;
  /** The computer of the parent. */
  computerId?: ComputerId;
  shownRowKeys?: ReadonlySet<string>;
}): { rows: readonly SubagentView[]; targetOf: SubagentTargetOf } {
  const targetOf = useSubagentTarget(normalizeComputerId(computerId));
  const listedRowKeys = useSessionListShownRowKeys(
    subagents.some(subagent => Boolean(subagent.computer))
  );
  const rows = subagents.filter(subagent => {
    const rowKey = subagentSessionRowKey(subagent, targetOf(subagent, workspaceId), computerId);
    if (rowKey === null) return true;
    return !shownRowKeys?.has(rowKey) && !(subagent.computer && listedRowKeys.has(rowKey));
  });
  return { rows, targetOf };
}
