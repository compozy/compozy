import { createContext } from "react";

export interface SessionMessageEdit {
  active: boolean;
  pending: boolean;
  start: (messageId: string, text: string) => void;
  cancel: () => void;
  /** Empty text ends the edit, because it leaves nothing to send. */
  composerEmptied: () => void;
  submit: () => Promise<void>;
}

export const SessionMessageEditContext = createContext<SessionMessageEdit | null>(null);
