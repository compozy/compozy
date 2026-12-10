import { createContext } from "react";

import type { SessionThreadFoldSet } from "@/systems/session/lib/session-sidebar-scope";

/** The draft's own state for its rows: the open session and the list's thread folds. */
export interface TreeLook {
  /** The open session's row. */
  currentRow: string | null;
  /** The production fold rule: the archive folds, a Filter opens its context threads. */
  folds: SessionThreadFoldSet;
}

export const TreeLookContext = createContext<TreeLook>({
  currentRow: null,
  folds: { has: () => false },
});
