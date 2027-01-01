import {
  createThreadStableValue,
  deriveTurnOutcomes,
  type RestartOutcomes,
  restartOutcomes,
  sameEntries,
  type SessionTurnOutcomes,
} from "@compozy/client-core/transcript";
import { shallowEqual } from "@xstate/store";
import type { ReactNode } from "react";

import { useSessionTranscriptThreadState } from "../hooks/use-session-transcript-thread-messages";
import {
  SessionActiveTurnContext,
  SessionRestartOutcomesContext,
  SessionThreadRunningContext,
  SessionTurnOutcomesContext,
} from "./session-turn-outcomes-context-value";

// Cached by the message list's identity: a pure function of the loaded thread.
const outcomesByMessages = new WeakMap<object, SessionTurnOutcomes>();
// Every mounted message reads this context, so a delta that ends no turn keeps the same index.
const stableOutcomes = createThreadStableValue<SessionTurnOutcomes>(
  (held, next) =>
    held.size === next.size &&
    [...next].every(([turnId, outcome]) => shallowEqual(held.get(turnId), outcome))
);

function outcomesFor(messages: readonly object[]): SessionTurnOutcomes {
  const cached = outcomesByMessages.get(messages);
  if (cached) return cached;
  const outcomes = stableOutcomes(messages, deriveTurnOutcomes(messages));
  outcomesByMessages.set(messages, outcomes);
  return outcomes;
}

const stableRestarts = createThreadStableValue<RestartOutcomes>(sameEntries);

/** Makes every turn's recorded end available to the messages that render its calls. */
export function SessionTurnOutcomesProvider({
  children,
  activeTurnId,
  running = false,
}: {
  children: ReactNode;
  activeTurnId?: string;
  running?: boolean;
}) {
  const { messages } = useSessionTranscriptThreadState();
  return (
    <SessionThreadRunningContext value={running}>
      <SessionActiveTurnContext value={activeTurnId}>
        <SessionTurnOutcomesContext value={outcomesFor(messages)}>
          <SessionRestartOutcomesContext
            value={stableRestarts(messages, restartOutcomes(messages))}
          >
            {children}
          </SessionRestartOutcomesContext>
        </SessionTurnOutcomesContext>
      </SessionActiveTurnContext>
    </SessionThreadRunningContext>
  );
}
