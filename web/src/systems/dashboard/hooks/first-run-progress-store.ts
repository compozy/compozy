import { createStore } from "@xstate/store";
import { persist } from "@xstate/store/persist";
import { useSelector } from "@xstate/store-react";

import type { FirstTaskScope } from "../types";

/** The run that Home shows. The daemon owns its state and its result. */
export interface FirstRunTaskRef {
  id: string;
  title?: string;
  /** Absent for a run that another window started. */
  startedAt?: number;
}

/** What one person did with the first run of one project. */
export interface FirstRunProgress {
  /** The person chose the present start buttons. */
  skipped?: boolean;
  /** The person started a task, so Home keeps the first run until they leave it. */
  started?: boolean;
  run?: FirstRunTaskRef;
}

interface FirstRunProgressContext {
  byScope: Record<string, FirstRunProgress>;
}

export function firstRunScopeKey(scope: FirstTaskScope): string {
  return JSON.stringify([scope.profile, scope.workspace]);
}

function update(
  context: FirstRunProgressContext,
  scopeKey: string,
  progress: FirstRunProgress
): FirstRunProgressContext {
  return { byScope: { ...context.byScope, [scopeKey]: progress } };
}

export const firstRunProgressStore = createStore({
  context: { byScope: {} } as FirstRunProgressContext,
  on: {
    skipped: (context, event: { scopeKey: string }) =>
      update(context, event.scopeKey, { skipped: true }),
    runStarted: (context, event: { scopeKey: string; run: FirstRunTaskRef }) =>
      update(context, event.scopeKey, { started: true, run: event.run }),
    /** Back to the goals. The first run stays until the person skips it. */
    runClosed: (context, event: { scopeKey: string }) =>
      update(context, event.scopeKey, { started: true }),
    /** The result became a session or a routine, so the first run is complete. */
    completed: (context, event: { scopeKey: string }) =>
      update(context, event.scopeKey, { skipped: true }),
  },
}).with(persist({ name: "compozy:first-run:v1" }));

const NO_PROGRESS: FirstRunProgress = {};

export function useFirstRunProgress(scopeKey: string | null): FirstRunProgress {
  return useSelector(firstRunProgressStore, snapshot =>
    scopeKey === null ? NO_PROGRESS : (snapshot.context.byScope[scopeKey] ?? NO_PROGRESS)
  );
}
