import { createContext } from "react";

import type { sessionListShownRowsLogic } from "../lib/session-list-shown-rows";

export type SessionListShownRowsStore = ReturnType<typeof sessionListShownRowsLogic.createStore>;

/** Where each block of a session list says which sessions it shows. Absent outside a list. */
export const SessionListShownRowsContext = createContext<SessionListShownRowsStore | null>(null);
