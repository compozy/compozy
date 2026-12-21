import {
  buildTerminalQuote,
  copySourcedTerminalQuote,
  type TerminalErrorPreview,
  terminalQuoteFromSelection,
  type TerminalQuote,
} from "@/systems/terminal/parts";

import { stageChosenSessionTerminalQuote } from "./session-terminal-quote";

export interface TerminalQuoteSelection {
  startLine: number;
  text: string;
}

type TerminalExcerpt = TerminalQuoteSelection | TerminalErrorPreview;

function quoteFromExcerpt(id: string, excerpt: TerminalExcerpt): TerminalQuote {
  if ("startLine" in excerpt) return terminalQuoteFromSelection(id, excerpt);
  return buildTerminalQuote({
    source: excerpt.source,
    ...(excerpt.origin === "command" ? { commandId: id } : { terminalId: id }),
    lines: excerpt.text.replace(/\r\n?/g, "\n").split("\n"),
  });
}

export interface TerminalQuoteHost {
  /** The active conversation's session row key. */
  getActiveSessionId: () => string | null;
  /**
   * Opens the session picker with the quote the chosen session must receive.
   * After pick, call `stageChosenSessionTerminalQuote(sessionId, quote)`.
   */
  openSessionPicker: (quote: TerminalQuote) => void;
  startSessionWithQuote: (quote: TerminalQuote) => void;
  activateSession: (sessionId: string) => void;
}

/**
 * The quote action API the terminal window / pipe pane must call.
 *
 * Host seam (do not absorb those files here — post-cherry-pick):
 * - `onCopySelection` → `actions.onCopySelection` / sourced clipboard bytes
 * - `onChooseSession(terminalId, selection)` → picker with the quote, then
 *   `stageChosenSessionTerminalQuote(chosenId, quote)` — never thread mount
 * - `onStartSession` → `openWithTerminalQuote(quote)` / `actions.onStartSession`
 * - `onOpenSettings` → `/settings/terminal`
 * - `terminal-pipe-log-pane.tsx` mounts `TerminalSelectionActions` and passes
 *   `firstLineNumber` as `selection.startLine`
 */
export function createTerminalQuoteHostActions(host: TerminalQuoteHost) {
  return {
    onSendSelection(sourceId: string, excerpt: TerminalExcerpt): void {
      const sessionId = host.getActiveSessionId();
      if (!sessionId) return;
      const quote = quoteFromExcerpt(sourceId, excerpt);
      stageChosenSessionTerminalQuote(sessionId, quote);
      host.activateSession(sessionId);
    },
    onCopySelection(terminalId: string, selection: TerminalQuoteSelection): void {
      void copySourcedTerminalQuote(terminalId, selection);
    },
    onChooseSession(sourceId: string, excerpt: TerminalExcerpt): void {
      host.openSessionPicker(quoteFromExcerpt(sourceId, excerpt));
    },
    onStartSession(sourceId: string, excerpt: TerminalExcerpt): void {
      host.startSessionWithQuote(quoteFromExcerpt(sourceId, excerpt));
    },
  };
}
