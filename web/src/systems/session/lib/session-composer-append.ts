import type { ComputerId } from "@/lib/computer-scope";

import { sessionStore } from "../stores/session-store";
import { sessionRowKeyFor } from "./session-row-ref";

/**
 * Adds `text` after the draft in session `sessionId`'s composer and focuses it (S6 "Send to
 * main"). The composer owns the merge, so the operator's own draft is never replaced.
 */
export function appendToSessionComposer(
  sessionId: string,
  computerId: ComputerId | undefined,
  text: string
): void {
  sessionStore.trigger.composerTextAppended({
    sessionId: sessionRowKeyFor({ id: sessionId, computerId }),
    text,
  });
}
