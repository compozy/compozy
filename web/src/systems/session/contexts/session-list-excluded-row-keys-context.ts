import { createContext } from "react";

/**
 * Row keys (`sessionRowKeyFor(session)`) currently elevated in the expanded `Needs you` top tab
 * so lower list groups/flat threads never duplicate those rows on screen (`_uiux.md` S1).
 */
export const SessionListExcludedRowKeysContext = createContext<ReadonlySet<string> | null>(null);
