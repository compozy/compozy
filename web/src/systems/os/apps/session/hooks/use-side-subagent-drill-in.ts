import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  isSubagentStoppable,
  subagentNavigationTarget,
  type SubagentNavigation,
  type SubagentView,
  useSessionSubagents,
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
 * session can be stopped (when not read-only) or opened in a full window.
 */
export function useSideSubagentDrillIn({
  sideId,
  subagent: opened,
  workspaceId,
  readOnly,
}: SessionSideSubagentViewProps) {
  const computerId = useCurrentComputerId();
  const roster = useSessionSubagents(workspaceId, sideId);
  const subagent = roster.subagents.find(row => row.id === opened.id) ?? opened;
  const delegated = subagent.origin === "delegated" && Boolean(subagent.child_session_id);
  const target = delegated ? subagentNavigationTarget(subagent, workspaceId, computerId) : null;
  const stoppable = delegated && !readOnly && isSubagentStoppable(subagent);
  return { roster, subagent, delegated, target, stoppable };
}
