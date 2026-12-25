import { createContext } from "react";

import type { SessionMessageFile } from "@/systems/session/lib/session-attachment-items";

export interface SessionMessageEdit {
  active: boolean;
  pending: boolean;
  /** The files of the message are on their way back to the composer: a send now would lose them. */
  loadingFiles: boolean;
  /** Names of the files that could not come back. */
  missingFiles: readonly string[];
  start: (messageId: string, text: string, files: readonly SessionMessageFile[]) => void;
  cancel: () => void;
  /** A composer without text and files ends the edit, because it leaves nothing to send. */
  composerEmptied: () => void;
  submit: () => Promise<void>;
}

export const SessionMessageEditContext = createContext<SessionMessageEdit | null>(null);
