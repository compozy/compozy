import { createStoreLogic } from "@xstate/store";

import type { FirstTaskGoal } from "../types";

interface FirstRunViewContext {
  goal: FirstTaskGoal | null;
  taskId: string | null;
  /** A provider that the person chose here. `null` is the default provider. */
  provider: string | null;
  text: string;
  /**
   * One confirmation has one key. It stays while the result is unknown, so a second click reads the
   * same run and cannot start another one.
   */
  attemptKey: string | null;
  starting: boolean;
  startError: string | null;
  /** The reads of the refused preview. `null` when the preview did not change. */
  changedFrom: readonly string[] | null;
}

type FirstRunViewEvents = {
  goalChosen: { goal: FirstTaskGoal };
  taskOpened: { taskId: string };
  taskClosed: {};
  providerChosen: { provider: string };
  textChanged: { text: string };
  startRequested: { attemptKey: string };
  started: {};
  startFailed: { message: string; refused: boolean };
  previewChanged: { reads: readonly string[] };
};

const CLEAR_ATTEMPT = {
  attemptKey: null,
  starting: false,
  startError: null,
  changedFrom: null,
} as const;

export const firstRunViewLogic = createStoreLogic<FirstRunViewContext, FirstRunViewEvents>({
  context: { goal: null, taskId: null, provider: null, text: "", ...CLEAR_ATTEMPT },
  on: {
    goalChosen: (context, event) => ({ ...context, goal: event.goal }),
    taskOpened: (context, event) => ({
      ...context,
      ...CLEAR_ATTEMPT,
      taskId: event.taskId,
      text: "",
    }),
    taskClosed: context => ({ ...context, ...CLEAR_ATTEMPT, taskId: null, text: "" }),
    providerChosen: (context, event) => ({
      ...context,
      ...CLEAR_ATTEMPT,
      provider: event.provider,
    }),
    textChanged: (context, event) => ({
      ...context,
      text: event.text,
      attemptKey: context.starting ? context.attemptKey : null,
    }),
    startRequested: (context, event) =>
      context.starting
        ? undefined
        : { ...context, attemptKey: event.attemptKey, starting: true, startError: null },
    /** From here the run names its task, which can be another one that was already in progress. */
    started: context => ({ ...context, ...CLEAR_ATTEMPT, taskId: null }),
    startFailed: (context, event) => ({
      ...context,
      attemptKey: event.refused ? null : context.attemptKey,
      starting: false,
      startError: event.message,
    }),
    previewChanged: (context, event) => ({
      ...context,
      ...CLEAR_ATTEMPT,
      changedFrom: event.reads,
    }),
  },
});
