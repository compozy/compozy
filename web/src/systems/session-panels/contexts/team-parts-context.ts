import { createContext } from "react";

import { teamPartsLogic, type TeamPartsStore } from "../stores/team-parts-store";

/** Without a panel connection, as in a story, an open part waits. A fixture can give a full store. */
export const TeamPartsContext = createContext<TeamPartsStore>(
  teamPartsLogic.createStore(undefined)
);
