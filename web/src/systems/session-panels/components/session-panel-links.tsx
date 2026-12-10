import { createContext } from "react";

/**
 * The window's links for panel content: a `session` span opens that session. The session window
 * provides it around its right region; without it a session span reads as plain text.
 */
export interface SessionPanelLinks {
  onOpenSession?: (sessionId: string) => void;
}

export const SessionPanelLinksContext = createContext<SessionPanelLinks>({});
