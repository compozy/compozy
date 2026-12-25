import { useComputers } from "@/systems/computers";

/**
 * Whether the schedule editor asks where the job runs: a remote computer is enabled, or this
 * computer runs no agents. The form reads it to number the steps that follow.
 */
export function useAutomationComputerStep(): boolean {
  const { computerViews, localView } = useComputers();
  return computerViews.some(computer => computer.enabled) || !localView.localRunAgents;
}
