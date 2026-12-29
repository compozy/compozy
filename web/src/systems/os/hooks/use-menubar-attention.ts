import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { useScriptApprovals } from "@/systems/agent";
import { useComputers } from "@/systems/computers";
import { useComputersDeviceConfirmations } from "@/systems/credentials";

import type { DesktopOverlay } from "./use-desktop-overlays";
import { useMenubarAttentionSelection } from "./use-menubar-attention-selection";

/** What the bell acts on: notification rows to focus, and what waits for a decision in place. */
export function useMenubarAttention(
  onOverlayOpenChange: (overlay: DesktopOverlay, open: boolean) => void,
  bellOpen: boolean
) {
  const scriptApprovals = useScriptApprovals({ open: bellOpen });
  // The shell reads the registry. A device here can approve for other computers too.
  const { enabledComputers } = useComputers({ passive: true });
  const deviceConfirmations = useComputersDeviceConfirmations([
    LOCAL_COMPUTER_ID,
    ...enabledComputers.flatMap(({ id, status }) => (status === "connected" ? [id] : [])),
  ]);
  return {
    focusAttentionRow: useMenubarAttentionSelection(onOverlayOpenChange),
    scriptApprovals,
    deviceConfirmations,
    /** The decisions that no notification counts. */
    waitingCount: scriptApprovals.items.length + deviceConfirmations.devices.length,
  };
}
