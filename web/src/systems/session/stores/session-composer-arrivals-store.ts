import { createStoreLogic } from "@xstate/store";

/** What another window sent to a composer: text that says where it is from, and maybe a file. */
export interface SessionComposerArrival {
  file?: File;
  text: string;
}

interface SessionComposerArrivalsState {
  /** By session row key, oldest first. */
  arrivals: Readonly<Record<string, readonly SessionComposerArrival[]>>;
}

type SessionComposerArrivalsEvents = {
  arrived: { sessionId: string; arrival: SessionComposerArrival };
  taken: { sessionId: string };
};

const sessionComposerArrivalsLogic = createStoreLogic<
  SessionComposerArrivalsState,
  SessionComposerArrivalsEvents
>({
  context: { arrivals: {} },
  on: {
    arrived: ({ arrivals }, { sessionId, arrival }) => ({
      arrivals: { ...arrivals, [sessionId]: [...(arrivals[sessionId] ?? []), arrival] },
    }),
    taken: ({ arrivals }, { sessionId }) => {
      if (!arrivals[sessionId]) return undefined;
      const { [sessionId]: _taken, ...rest } = arrivals;
      return { arrivals: rest };
    },
  },
});

/**
 * One store for the whole app. The gesture starts in one window and lands in the composer of
 * another, which can open later, so the hand-off waits here until that composer takes it.
 */
export const sessionComposerArrivalsStore = sessionComposerArrivalsLogic.createStore();

/** Hands the waiting items to one composer. A second composer of the session gets none. */
export function takeSessionComposerArrivals(sessionId: string): readonly SessionComposerArrival[] {
  const waiting = sessionComposerArrivalsStore.getSnapshot().context.arrivals[sessionId] ?? [];
  sessionComposerArrivalsStore.trigger.taken({ sessionId });
  return waiting;
}
