import type { SessionPayload } from "@/systems/session";

import { browserWindowSessionKey } from "./browser-window-identity";
import type { OsWindow } from "./os-types";
import { sessionWindowLookupKey } from "./session-window-identity";

/**
 * Finds the session that names a window: the session of a session window, or the session a Browser
 * belongs to. Only a session window also takes the icon and the state of its session.
 */
export function windowSessionLookup(sessionById: ReadonlyMap<string, SessionPayload>) {
  return (win: OsWindow): SessionPayload | undefined => {
    const key = win.app === "session" ? sessionWindowLookupKey(win) : browserWindowSessionKey(win);
    return key ? sessionById.get(key) : undefined;
  };
}
