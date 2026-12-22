import type { ComputerId } from "@/lib/computer-scope";

import {
  sessionComposerArrivalsStore,
  type SessionComposerArrival,
} from "../stores/session-composer-arrivals-store";
import { sessionStore } from "../stores/session-store";
import { sessionRowKeyFor } from "./session-row-ref";
import { markdownQuote } from "./session-side";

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

/** Text of a page as a Markdown quote, with the address of the page below it. */
export function quotePageText(text: string, url: string): string {
  return `${markdownQuote(text.trim().replace(/\r\n?/g, "\n"))}\n\n${url}`;
}

/**
 * Adds an arrival's text after the draft in session `sessionId`'s composer and attaches its file. A
 * composer that is not on screen takes both when it opens.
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
