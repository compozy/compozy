import { createContext } from "react";

import type { TalkMessage, TalkNode, TalkPair } from "./talk-types";

/** What the open preview of a node shows at the moment of the clock. */
export interface TalkMapMoment {
  messages: readonly TalkMessage[];
  pairs: readonly TalkPair[];
  nodes: ReadonlyMap<string, TalkNode>;
  now: number;
}

/** Only the open preview reads it, so a step of the clock does not reach the nodes. */
export const TalkMapMomentContext = createContext<TalkMapMoment>({
  messages: [],
  pairs: [],
  nodes: new Map(),
  now: 0,
});
