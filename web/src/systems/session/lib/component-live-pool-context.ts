import { createContext } from "react";

import { componentLivePool, type ComponentLivePool } from "./component-live-pool";

/** The live-session slots the transcript cards of this client share. */
export const ComponentLivePoolContext = createContext<ComponentLivePool>(componentLivePool);
