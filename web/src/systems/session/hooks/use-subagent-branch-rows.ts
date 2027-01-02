import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SubagentView } from "../components/subagents/types";
import { subagentSessionRowKey } from "../lib/subagent-navigation";
import { useSessionListShownRowKeys } from "./use-session-list-shown-rows";
import { useSubagentTarget, type SubagentTargetOf } from "./use-subagent-target";

/**
 * The subagents that a parent's branch lists. It leaves out a subagent that the list already shows
 * as a session row: one that the thread shows outside its fold (`shownRowKeys`), or one in the
 * section of the computer that runs it. The subagent comes back when that row leaves the screen.
 * `shownElsewhere` counts the subagents in the sections of their computers when no row is left.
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
}): {
  rows: readonly SubagentView[];
  shownElsewhere: number;
  targetOf: SubagentTargetOf;
} {
  const targetOf = useSubagentTarget(normalizeComputerId(computerId));
  const listedRowKeys = useSessionListShownRowKeys(
    subagents.some(subagent => Boolean(subagent.computer))
  );
  const rows: SubagentView[] = [];
  let underComputers = 0;
  for (const subagent of subagents) {
    const rowKey = subagentSessionRowKey(subagent, targetOf(subagent, workspaceId), computerId);
    if (rowKey !== null && shownRowKeys?.has(rowKey)) continue;
    if (rowKey !== null && subagent.computer && listedRowKeys.has(rowKey)) underComputers += 1;
    else rows.push(subagent);
  }
  return { rows, shownElsewhere: rows.length === 0 ? underComputers : 0, targetOf };
}
