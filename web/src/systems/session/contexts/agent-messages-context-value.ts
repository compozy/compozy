import type { AgentMessageIndex } from "@compozy/client-core/transcript";
import { createContext } from "react";

import type { SessionWindowDrawerStore } from "./session-window-drawer-store";

/**
 * The drawer that opens the agent messages of this transcript. Each `SessionThread` sets its own
 * value. Null means that this transcript has no drawer, so it shows a card for each message.
 */
export const AgentMessagesDrawerContext = createContext<SessionWindowDrawerStore | null>(null);

/** The index of this transcript. Null when `AgentMessagesDrawerContext` is null. */
export const AgentMessageIndexContext = createContext<AgentMessageIndex | null>(null);
