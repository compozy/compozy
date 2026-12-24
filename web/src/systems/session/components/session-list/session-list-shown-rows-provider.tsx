import { useStore } from "@xstate/store-react";
import type { ReactNode } from "react";

import { SessionListShownRowsContext } from "../../contexts/session-list-shown-rows-context-value";
import { sessionListShownRowsLogic } from "../../lib/session-list-shown-rows";

/** Each list keeps its own rows: two windows can show the same session. */
export function SessionListShownRowsProvider({ children }: { children: ReactNode }) {
  const store = useStore(sessionListShownRowsLogic);
  return <SessionListShownRowsContext value={store}>{children}</SessionListShownRowsContext>;
}
