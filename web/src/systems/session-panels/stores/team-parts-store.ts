import { createStoreLogic } from "@xstate/store";

import { NO_PARTS, teamPartsTransitions, type PartsState } from "../lib/team-run/parts";

type PartsTransitions = typeof teamPartsTransitions;
type PartsEvents = { [K in keyof PartsTransitions]: Parameters<PartsTransitions[K]>[1] };

/** The parts of one open team panel: what is open, what is asked, and the pages so far. */
export const teamPartsLogic = createStoreLogic<
  PartsState,
  PartsEvents,
  never,
  Partial<PartsState> | undefined
>({
  context: held => ({ ...NO_PARTS, ...held }),
  on: teamPartsTransitions,
});

export type TeamPartsStore = ReturnType<typeof teamPartsLogic.createStore>;
