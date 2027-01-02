import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";
import { useComputers } from "@/systems/computers";

import type { SubagentView } from "../components/subagents/types";
import { withSubagentComputers } from "../lib/subagent-computers";

/**
 * Completes subagent views from the computer registry. Only containers call it: the cards, rosters
 * and details stay plain views that prototypes can render. `parentComputerId` is the computer of
 * the parent; the default is the computer of the surface.
 */
export function useSubagentComputers(
  parentComputerId?: ComputerId
): (subagent: SubagentView) => SubagentView {
  const computerId = useCurrentComputerId(parentComputerId);
  const { computers, local } = useComputers({ passive: true });
  return subagent => withSubagentComputers(subagent, computerId, { computers, local });
}
