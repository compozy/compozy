import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { useScriptApprovals } from "@/systems/agent";
import { useCredentialSupport, useDeviceConfirmations } from "@/systems/credentials";

import type { DesktopOverlay } from "./use-desktop-overlays";
import { useMenubarAttentionSelection } from "./use-menubar-attention-selection";

/** What the bell acts on: notification rows to focus, and what waits for a decision in place. */
export function useMenubarAttention(
  onOverlayOpenChange: (overlay: DesktopOverlay, open: boolean) => void,
  bellOpen: boolean
) {
  const scriptApprovals = useScriptApprovals({ open: bellOpen });
  const deviceConfirmations = useDeviceConfirmations(
    LOCAL_COMPUTER_ID,
    useCredentialSupport(LOCAL_COMPUTER_ID)
  );
  return {
    focusAttentionRow: useMenubarAttentionSelection(onOverlayOpenChange),
    scriptApprovals,
    deviceConfirmations,
    /** The decisions that no notification counts. */
    waitingCount: scriptApprovals.items.length + deviceConfirmations.devices.length,
  };
}
