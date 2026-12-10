import { createStore } from "@xstate/store";

import { INITIAL_PANEL_ACTIONS, panelActionTransitions } from "../lib/panel-actions";

/** One open panel's action state: in-flight, denied and failed actions, and the open confirmation. */
export function createPanelActionStore() {
  return createStore({ context: { ...INITIAL_PANEL_ACTIONS }, on: panelActionTransitions });
}

export type PanelActionStore = ReturnType<typeof createPanelActionStore>;
