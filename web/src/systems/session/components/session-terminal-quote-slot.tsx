"use client";

import { TerminalQuoteBlock } from "@/systems/terminal/parts";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { useSessionTerminalQuote } from "../hooks/use-session-terminal-quote";
import { clearSessionTerminalQuote } from "../lib/session-terminal-quote";
import { sessionRowKey } from "../lib/session-row-ref";

export interface SessionTerminalQuoteSlotProps {
  sessionId: string;
}

/**
 * The terminal excerpt waiting in the composer stack.
 *
 * The chip is how a person sees where the excerpt came from and takes it back
 * out. The envelope stays in the quote store until send.
 */
export function SessionTerminalQuoteSlot({ sessionId }: SessionTerminalQuoteSlotProps) {
  const sessionKey = sessionRowKey({ sessionId, computerId: useCurrentComputerId() });
  const quote = useSessionTerminalQuote(sessionKey);
  if (!quote) return null;
  return (
    <TerminalQuoteBlock onRemove={() => clearSessionTerminalQuote(sessionKey)} quote={quote} />
  );
}
