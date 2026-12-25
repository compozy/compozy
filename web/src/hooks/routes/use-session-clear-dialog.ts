import { useState } from "react";

/** The clear request of the page controls, as its confirmation dialog needs it. */
interface SessionClearRequest {
  /** Sends the request. `onCleared` runs only after the daemon cleared the conversation. */
  handleClear: (onCleared?: () => void) => void;
  isClearing: boolean;
  /** Forgets the error of an earlier attempt. */
  resetClear: () => void;
}

export interface UseSessionClearDialogResult {
  open: boolean;
  setOpen: (open: boolean) => void;
  openDialog: () => void;
  confirmClear: () => void;
}

/**
 * Bundles the session-detail clear-conversation confirmation dialog's open state
 * and confirm handler so the destructive clear action lives in the topbar (not the
 * composer) while the route component stays under the
 * `compozy-react/max-component-complexity` hook ceiling.
 *
 * The dialog is the only place that shows the progress and the refusal of a clear, so it stays
 * open until the daemon answers.
 */
export function useSessionClearDialog({
  handleClear,
  isClearing,
  resetClear,
}: SessionClearRequest): UseSessionClearDialogResult {
  const [open, setDialogOpen] = useState(false);
  const setOpen = (next: boolean) => {
    if (!isClearing) setDialogOpen(next);
  };
  const openDialog = () => {
    if (!isClearing) resetClear();
    setDialogOpen(true);
  };
  const confirmClear = () => handleClear(() => setDialogOpen(false));
  return { open, setOpen, openDialog, confirmClear };
}
