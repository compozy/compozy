import { createContext } from "react";

export interface TreeLook {
  /** The list is the Archived shelf. */
  archive: boolean;
  /** The open session's row. */
  currentRow: string | null;
  /** Threads whose branch starts open. */
  expanded: ReadonlySet<string>;
  /** Filters apply: a context thread opens on its matches. */
  filtering: boolean;
}

export const TreeLookContext = createContext<TreeLook>({
  archive: false,
  currentRow: null,
  expanded: new Set(),
  filtering: false,
});
