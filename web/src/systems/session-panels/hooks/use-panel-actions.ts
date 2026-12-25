import { getLocale } from "@compozy/i18n";
import { useState } from "react";

import { invokeSessionPanelAction, type PanelScope } from "../adapters/session-panels-api";
import {
  actionIsRunning,
  nextPanelActionRequest,
  panelActionFailure,
  panelActionOutcomeUnknown,
} from "../lib/panel-actions";
import { createPanelActionStore, type PanelActionStore } from "../stores/panel-action-store";
import type { PanelAction, PanelActionRequest, PanelActionResponse } from "../types";

export interface RunPanelActionDeps {
  store: PanelActionStore;
  invoke: (body: PanelActionRequest) => Promise<PanelActionResponse>;
  /** The panel revision that the operator sees now; null while no tree is drawn. */
  revision: () => string | null;
  /** `action_stale`: the host reloads the panel. */
  onStale: () => void;
}

export interface RunPanelActionOptions {
  onResult?: (result: PanelActionResponse["result"]) => void;
  fields?: Record<string, unknown>;
  confirmed?: boolean;
  revision?: string;
}

/**
 * Runs one panel action (ADR-007). A second run of an action in flight does nothing. An action
 * with a confirmation opens the host-drawn dialog first. Returns true when the tool ran.
 */
export async function runPanelAction(
  deps: RunPanelActionDeps,
  action: PanelAction,
  options: RunPanelActionOptions = {}
): Promise<boolean> {
  const { store } = deps;
  if (actionIsRunning(store.getSnapshot().context, action.id)) return false;
  const revision = options.revision ?? deps.revision();
  if (!revision) return false;
  if (action.confirm && !options.confirmed) {
    store.trigger.confirmRequested({ action, fields: options.fields, revision });
    return false;
  }
  const request = nextPanelActionRequest(store.getSnapshot().context.unknownOutcome[action.id], {
    revision,
    actionId: action.id,
    fields: options.fields,
    confirmed: Boolean(options.confirmed),
  });
  store.trigger.started({ actionId: action.id });
  try {
    const response = await deps.invoke(request);
    store.trigger.succeeded({ actionId: action.id });
    options.onResult?.(response.result);
    return true;
  } catch (error) {
    const failure = panelActionFailure(error, getLocale());
    const unknownOutcome = panelActionOutcomeUnknown(error) ? request : undefined;
    store.trigger.failed({ actionId: action.id, failure, unknownOutcome });
    if (failure.kind === "stale") deps.onStale();
    return false;
  }
}

export interface UsePanelActionsResult {
  store: PanelActionStore;
  run: (action: PanelAction, options?: RunPanelActionOptions) => Promise<boolean>;
  /** The operator accepted the open confirmation. */
  confirm: () => void;
  cancelConfirm: () => void;
}

/** The action runner of one open panel. */
export function usePanelActions(input: {
  scope: PanelScope;
  panelId: string;
  revision: () => string | null;
  onStale: () => void;
}): UsePanelActionsResult {
  const [store] = useState(createPanelActionStore);
  const deps: RunPanelActionDeps = {
    store,
    invoke: body => invokeSessionPanelAction(input.scope, input.panelId, body),
    revision: input.revision,
    onStale: input.onStale,
  };
  const run = (action: PanelAction, options?: RunPanelActionOptions) =>
    runPanelAction(deps, action, options);
  return {
    store,
    run,
    confirm: () => {
      const pending = store.getSnapshot().context.confirming;
      store.trigger.confirmClosed();
      if (pending) {
        void run(pending.action, {
          fields: pending.fields,
          confirmed: true,
          revision: pending.revision,
        });
      }
    },
    cancelConfirm: () => store.trigger.confirmClosed(),
  };
}
