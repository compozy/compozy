import { createContext } from "react";

/**
 * "Send to main" on a side chat reply (S6): adds the reply to the main session's composer.
 * Null outside a side chat, and when the main session can't take a prompt (archived, moved or
 * replaced), so the action is absent.
 */
export const SessionSideSendToMainContext = createContext<((text: string) => void) | null>(null);
