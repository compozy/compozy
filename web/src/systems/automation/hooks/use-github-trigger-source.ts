import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import { GITHUB_EXTENSION } from "../lib/automation-trigger-templates";
import { useExtensionInventory } from "@/systems/extensions";

/**
 * True when the extension that reads the issues is not on, so the trigger cannot start. Without an
 * answer, or for another computer, the trigger stays available and the daemon decides.
 */
export function useGithubTriggerMissing(computerId?: ComputerId): boolean {
  const local = !isRemoteComputerId(normalizeComputerId(computerId));
  const inventory = useExtensionInventory(local);
  if (!local || !inventory.isSuccess) return false;
  return !inventory.data.some(
    ({ extension }) => extension.name === GITHUB_EXTENSION && extension.enabled
  );
}
