import { createStore } from "@xstate/store";

import type { RestartAction } from "../types";

export interface RestartDialogState {
  open: boolean;
  /** Kept after the dialog closes, so its text stays during the exit. */
  action: RestartAction;
  /** An ended schedule whose notice the person closed, or that this page canceled. */
  dismissedScheduleId: string | null;
}

/** The menubar control of a waiting restart. */
export const RESTART_WAIT_CONTROL_ID = "os-menubar-restart-wait";

const initialRestartDialogState: RestartDialogState = {
  open: false,
  action: "restart",
  dismissedScheduleId: null,
};

/** The one restart dialog of this computer. Each entry point opens it. */
export const restartDialogStore = createStore({
  context: initialRestartDialogState,
  on: {
    restartDialogOpened: (context, event: { action: RestartAction }) => ({
      ...context,
      open: true,
      action: event.action,
    }),
    restartDialogClosed: context => ({ ...context, open: false }),
    endedScheduleDismissed: (context, event: { scheduleId: string }) => ({
      ...context,
      dismissedScheduleId: event.scheduleId,
    }),
    restartDialogReset: () => initialRestartDialogState,
  },
});
