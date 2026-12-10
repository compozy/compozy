import { createStore } from "@xstate/store";

import { INITIAL_PANEL_SESSION, panelSessionTransitions } from "../lib/panel-session";

/**
 * One open panel's host state: the drawn tree with its revision, patch, collection and resync
 * handling, and the connection phase (UT-043). The panel host owns one store per open panel.
 */
export function createPanelSessionStore() {
  return createStore({ context: { ...INITIAL_PANEL_SESSION }, on: panelSessionTransitions });
}

export type PanelSessionStore = ReturnType<typeof createPanelSessionStore>;
