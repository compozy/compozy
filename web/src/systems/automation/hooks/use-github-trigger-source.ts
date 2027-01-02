import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import { GITHUB_EXTENSION } from "../lib/automation-trigger-templates";
import { useExtensionInventory } from "@/systems/extensions";

/**
 * True when the extension that reads the issues is not on, so the trigger cannot start. Without an
 * answer, or for another computer, the trigger stays available and the daemon decides. Only an
 * event start reads the list.
 */
export function useGithubTriggerMissing(enabled: boolean, computerId?: ComputerId): boolean {
  const local = enabled && !isRemoteComputerId(normalizeComputerId(computerId));
  const inventory = useExtensionInventory(local);
  if (!local || !inventory.isSuccess) return false;
  return !inventory.data.some(
    ({ extension }) => extension.name === GITHUB_EXTENSION && extension.enabled
  );
}
