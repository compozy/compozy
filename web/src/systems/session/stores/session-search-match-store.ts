import { createStoreLogic } from "@xstate/store";

import type { SessionSearchMatchStep } from "../lib/session-search-match-window";

/** The match that the operator went to. `key` names the preview that the step belongs to. */
export type SessionSearchMatchPick = SessionSearchMatchStep & { readonly key: string };

interface SessionSearchMatchState {
  pick: SessionSearchMatchPick | null;
}

type SessionSearchMatchEvents = {
  stepped: { pick: SessionSearchMatchPick };
  /** The read of an end of the conversation is over. Without a match, the step ends where it is. */
  endSettled: { key: string; sequence: number | undefined };
};

/** The own steps of one preview through the matches of its conversation. */
export const sessionSearchMatchLogic = createStoreLogic<
  SessionSearchMatchState,
  SessionSearchMatchEvents
>({
  context: { pick: null },
  on: {
    stepped: (_context, event) => ({ pick: event.pick }),
    // From here it is a match as any other one, so a newer match does not move the reader.
    endSettled: ({ pick }, { key, sequence }) =>
      pick?.wrap && pick.key === key
        ? { pick: { key, sequence: sequence ?? pick.sequence } }
        : undefined,
  },
});
