import { createContext } from "react";

export interface SessionRewindTarget {
  messageId: string;
  checkpointIndex?: number;
  createdAtLabel?: string;
  promptPreview: string;
  attachmentCount: number;
  checkoutRoot?: string;
}

export type SessionRewindRequestHandler = (target: SessionRewindTarget) => void;

/** Opens the SessionRewindDialog for a chosen durable user message (`_uiux.md` S1–S2). */
export const SessionRewindContext = createContext<SessionRewindRequestHandler | null>(null);
