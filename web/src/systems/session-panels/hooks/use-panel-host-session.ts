import { useEffect, useEffectEvent } from "react";

import { usePanelActions, type UsePanelActionsResult } from "./use-panel-actions";
import {
  usePanelConnection,
  type UsePanelConnectionInput,
  type UsePanelConnectionResult,
} from "./use-panel-connection";

/** The connection and action runner of one open panel. */
export interface UsePanelHostSessionResult {
  connection: UsePanelConnectionResult;
  actions: UsePanelActionsResult;
}

/**
 * One open panel's view session and its action runner. A new tree revision resets action
 * outcomes, and a crashed panel reconnects when its extension reports healthy again.
 */
export function usePanelHostSession(
  input: UsePanelConnectionInput & { healthy: boolean }
): UsePanelHostSessionResult {
  const { healthy, ...connectionInput } = input;
  const connection = usePanelConnection(connectionInput);
  const actions = usePanelActions({
    scope: input.scope,
    panelId: input.panelId,
    revision: () => connection.store.getSnapshot().context.snapshot?.revision ?? null,
    onStale: connection.reload,
  });
  const revision = connection.state.snapshot?.revision;

  // A new tree carries new bindings: a denial or an error of the old revision no longer holds.
  useEffect(() => {
    actions.store.trigger.reset();
  }, [actions.store, revision]);

  // The extension came back after a crash: reconnect without the operator's Retry.
  const recover = useEffectEvent(() => {
    if (connection.store.getSnapshot().context.phase === "crashed") connection.retry();
  });
  useEffect(() => {
    if (healthy) recover();
  }, [healthy]);

  return { connection, actions };
}
