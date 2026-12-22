import type { ComputerId } from "@/lib/computer-scope";

import {
  sessionComposerArrivalsStore,
  type SessionComposerArrival,
} from "../stores/session-composer-arrivals-store";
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

/**
 * Attaches a file to session `sessionId`'s composer and adds its text after the draft. A composer
 * that is not on screen takes both when it opens.
 */
export function attachToSessionComposer(
  sessionId: string,
  computerId: ComputerId | undefined,
  arrival: SessionComposerArrival
): void {
  sessionComposerArrivalsStore.trigger.arrived({
    sessionId: sessionRowKeyFor({ id: sessionId, computerId }),
    arrival,
  });
}
