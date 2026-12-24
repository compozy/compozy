import { createStoreLogic } from "@xstate/store";

import { NO_PARTS, teamPartsTransitions, type PartsState } from "../lib/team-run/parts";

/** The parts of one open team panel: what is open, what is asked, and the pages so far. */
export const teamPartsLogic = createStoreLogic({
  context: (held: Partial<PartsState> | undefined): PartsState => ({ ...NO_PARTS, ...held }),
  on: teamPartsTransitions,
});

export type TeamPartsStore = ReturnType<typeof teamPartsLogic.createStore>;
