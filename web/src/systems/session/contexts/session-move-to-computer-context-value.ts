import { createContext } from "react";

import type { SessionPayload } from "../types";

/**
 * Opens "Continue on another computer" for a session, from its row menu, card or the palette.
 * Absent (null) outside a host and in a browser on a hosted route: the menu then hides the verb.
 */
export type SessionMoveToComputerRequest = (source: SessionPayload) => void;

export const SessionMoveToComputerContext = createContext<SessionMoveToComputerRequest | null>(
  null
);
