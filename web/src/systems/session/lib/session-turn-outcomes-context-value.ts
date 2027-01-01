import type { RestartOutcomes, SessionTurnOutcomes } from "@compozy/client-core/transcript";
import { createContext } from "react";

/** Per-turn end records across the loaded thread; `null` outside a thread. */
export const SessionTurnOutcomesContext = createContext<SessionTurnOutcomes | null>(null);

/** How each interrupted turn of the loaded thread ended; `null` outside a thread. */
export const SessionRestartOutcomesContext = createContext<RestartOutcomes | null>(null);

export const SessionActiveTurnContext = createContext<string | undefined>(undefined);

/** Whether the session currently has an active turn with a live status row underneath. */
export const SessionThreadRunningContext = createContext(false);
