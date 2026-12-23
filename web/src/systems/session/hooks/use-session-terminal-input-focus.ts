import { useSelector } from "@xstate/store-react";
import { useEffect, useEffectEvent, type RefObject } from "react";

import {
  claimSessionTerminalInputFocus,
  offerSessionTerminalInputFocus,
  sessionTerminalInputFocusStore,
} from "../lib/session-terminal-input-focus";

/** The request that a jump into this session names, or undefined when no jump waits. */
export function useSessionTerminalInputFocusRequest(sessionId: string) {
  return useSelector(sessionTerminalInputFocusStore, ({ context }) =>
    context.request?.sessionId === sessionId ? context.request : undefined
  );
}

/**
 * The caret of one card. A card that arrives first in its list takes the caret once, when the
 * person types nowhere else. A jump that names the card moves the caret there, and retries each
 * frame while the window settles.
 */
export function useSessionTerminalInputFocus(
  cardRef: RefObject<HTMLElement | null>,
  { sessionId, requestId, first }: { sessionId: string; requestId: string; first: boolean }
): void {
  const arrive = useEffectEvent((card: HTMLElement) => {
    if (first) offerSessionTerminalInputFocus(card);
  });
  useEffect(() => {
    if (cardRef.current) arrive(cardRef.current);
  }, [cardRef]);

  const request = useSessionTerminalInputFocusRequest(sessionId);
  const named = request && (request.requestId === null ? first : request.requestId === requestId);
  const key = named ? request.key : null;
  useEffect(() => {
    if (key === null) return undefined;
    let frame = 0;
    const attempt = () => {
      frame = 0;
      if (!cardRef.current || claimSessionTerminalInputFocus(key, cardRef.current)) return;
      frame = requestAnimationFrame(attempt);
    };
    attempt();
    return () => {
      if (frame !== 0) cancelAnimationFrame(frame);
    };
  }, [cardRef, key]);
}
