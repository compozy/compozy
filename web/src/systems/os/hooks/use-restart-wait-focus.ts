import { useEffect, useRef } from "react";

import { restartDialogStore, useRestartDialogState } from "@/systems/settings";

/**
 * Gives focus to the control of a wait that this page just started. The control can mount after
 * the dialog closed, so the dialog cannot do it.
 */
export function useRestartWaitFocus(scheduleId: string) {
  const controlRef = useRef<HTMLButtonElement>(null);
  const isRequested = useRestartDialogState(state => state.focusWaitId === scheduleId);
  useEffect(() => {
    if (!isRequested) return;
    controlRef.current?.focus({ preventScroll: true });
    restartDialogStore.trigger.restartWaitFocused();
  }, [isRequested]);
  return controlRef;
}
