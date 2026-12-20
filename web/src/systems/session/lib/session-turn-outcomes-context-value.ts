import { createContext } from "react";

import type { SessionTurnOutcomes } from "./session-turn-outcomes";

/** Per-turn end records across the loaded thread; `null` outside a thread. */
export const SessionTurnOutcomesContext = createContext<SessionTurnOutcomes | null>(null);

export const SessionActiveTurnContext = createContext<string | undefined>(undefined);

/** Whether the session currently has an active turn with a live status row underneath. */
export const SessionThreadRunningContext = createContext(false);
