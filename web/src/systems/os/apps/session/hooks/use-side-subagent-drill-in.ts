import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  isSubagentStoppable,
  SUBAGENT_ROW_STOP_FAILED,
  subagentNavigationTarget,
  type SubagentNavigation,
  type SubagentView,
  useSessionSubagents,
  useSubagentStop,
} from "@/systems/session";

export interface SessionSideSubagentViewProps {
  /** The side chat that delegated the subagent. */
  sideId: string;
  sideTitle: string;
  /** The subagent as it was opened; the side chat's live roster refreshes it. */
  subagent: SubagentView;
  workspaceId: string;
  readOnly: boolean;
  navigation: SubagentNavigation;
  onBack: () => void;
  onHide: () => void;
}

/**
 * A side chat's subagent inspected inside the side panel (`_uiux.md` S5): the opened subagent as
 * the side chat's live roster reads it, and what it allows. Only a delegated subagent with its own
 * session can be stopped (when not read-only) or opened in a full window. A subagent the confirmed
 * roster no longer lists keeps its last view but offers no control. A failed stop raises a toast,
 * and Stop stays pending until the cancellation settles.
 */
export function useSideSubagentDrillIn({
  sideId,
  subagent: opened,
  workspaceId,
  readOnly,
}: SessionSideSubagentViewProps) {
  const computerId = useCurrentComputerId();
  const roster = useSessionSubagents(workspaceId, sideId);
  const listed = roster.subagents.find(row => row.id === opened.id);
  const subagent = listed ?? opened;
  const removed = listed === undefined && roster.confirmed;
  const delegated = subagent.origin === "delegated" && Boolean(subagent.child_session_id);
  const controllable = delegated && !removed;
  const target = controllable ? subagentNavigationTarget(subagent, workspaceId, computerId) : null;
  const stoppable = controllable && !readOnly && isSubagentStoppable(subagent);
  const stop = useSubagentStop(
    stoppable ? () => roster.stop(subagent) : undefined,
    SUBAGENT_ROW_STOP_FAILED,
    [subagent]
  );
  return { subagent, delegated, controllable, target, stoppable, stop };
}
