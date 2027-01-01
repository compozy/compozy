import { createStore } from "@xstate/store";

import type { RestartAction } from "../types";

export interface RestartDialogState {
  open: boolean;
  /** Kept after the dialog closes, so its text stays during the exit. */
  action: RestartAction;
  /** An ended schedule whose notice the person closed, or that this page canceled. */
  dismissedScheduleId: string | null;
  /**
   * The wait that this page just started. Its menubar control takes focus, because it replaces the
   * control that opened the dialog. The control can appear after the dialog is gone.
   */
  focusWaitId: string | null;
}

const initialRestartDialogState: RestartDialogState = {
  open: false,
  action: "restart",
  dismissedScheduleId: null,
  focusWaitId: null,
};

/** The one restart dialog of this computer. Each entry point opens it. */
export const restartDialogStore = createStore({
  context: initialRestartDialogState,
  on: {
    restartDialogOpened: (context, event: { action: RestartAction }) => ({
      ...context,
      open: true,
      action: event.action,
      focusWaitId: null,
    }),
    restartDialogClosed: context => ({ ...context, open: false }),
    restartWaitStarted: (context, event: { scheduleId: string }) => ({
      ...context,
      open: false,
      focusWaitId: event.scheduleId,
    }),
    restartWaitFocused: context => ({ ...context, focusWaitId: null }),
    endedScheduleDismissed: (context, event: { scheduleId: string }) => ({
      ...context,
      dismissedScheduleId: event.scheduleId,
    }),
    restartDialogReset: () => initialRestartDialogState,
  },
});
