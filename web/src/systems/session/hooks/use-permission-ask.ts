import { isReachRequest, reachQuestion, type PermissionRequest } from "@compozy/client-core";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { reachTerminalPermissionDetail, terminalPermissionDetail } from "@/systems/terminal/parts";

import { useReachPlace } from "./use-reach-place";

/**
 * What a permission request asks. A reach question names its place and shows the action of the tool
 * itself, so one answer covers both.
 */
export function usePermissionAsk(request: PermissionRequest) {
  const computerId = useCurrentComputerId();
  const reach = reachQuestion(request);
  const permission = reach?.action ?? request;
  const place = useReachPlace(reach?.place ?? null, computerId);
  const toolName = permission.toolId ?? permission.toolName;
  const isReach = isReachRequest(request);
  const reachDetail = reach ? reachTerminalPermissionDetail(toolName, permission.toolInput) : null;
  return {
    permission,
    isReach,
    /** The agent that a reach question names. */
    reachAgent: reach?.agent || null,
    place,
    // A reach request without its input names no terminal action.
    terminalDetail: isReach
      ? reachDetail
      : terminalPermissionDetail(toolName, permission.toolInput),
  };
}
