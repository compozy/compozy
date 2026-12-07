import { createStoreLogic } from "@xstate/store";

import type { TerminalQuote } from "@/systems/terminal";

/** The agent the composer's next send continues with, set in one session. */
export interface SessionComposerArmedSwitch {
  sessionId: string;
  agentName: string;
  /** One key per armed switch, kept across failures like the Continue dialog's. */
  idempotencyKey: string;
  /**
   * The session a refused send already created. The first one stays: a later refusal (an edited
   * message reusing the key is an idempotency conflict that names no child) never hides it.
   */
  committedChildId: string | null;
  /** The terminal quote that request carried; opening that session clears only this quote. */
  committedQuote: TerminalQuote | null;
}

interface SessionComposerAgentSwitchContext {
  armed: SessionComposerArmedSwitch | null;
}

/**
 * The composer agent switch of one session window. Choosing an agent sets the switch, a refusal
 * after the commit records the created session, and a landing or a cancel clears the switch.
 */
export const sessionComposerAgentSwitchLogic = createStoreLogic({
  context: (): SessionComposerAgentSwitchContext => ({ armed: null }),
  on: {
    /** Choosing the set agent again keeps its key and its created session. */
    agentChosen: (
      context,
      event: { sessionId: string; agentName: string; idempotencyKey: string }
    ) => {
      const armed = context.armed;
      if (armed?.sessionId === event.sessionId && armed.agentName === event.agentName) {
        return context;
      }
      return {
        armed: {
          sessionId: event.sessionId,
          agentName: event.agentName,
          idempotencyKey: event.idempotencyKey,
          committedChildId: null,
          committedQuote: null,
        },
      };
    },
    childCommitted: (
      context,
      { childSessionId, quote }: { childSessionId: string; quote: TerminalQuote | null }
    ) =>
      context.armed && context.armed.committedChildId === null
        ? { armed: { ...context.armed, committedChildId: childSessionId, committedQuote: quote } }
        : context,
    switchLanded: () => ({ armed: null }),
    /** Sends go to this session again, whatever agents the catalog still lists. */
    switchCancelled: () => ({ armed: null }),
  },
});
