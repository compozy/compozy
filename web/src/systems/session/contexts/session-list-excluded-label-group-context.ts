import { createContext } from "react";

/**
 * Label group ids represented by the enclosing `Group by: Label` section so rows omit the
 * redundant label chip for that group (e.g., `Needs me` inside the `Needs me` bucket).
 */
export const SessionListExcludedLabelGroupContext = createContext<ReadonlySet<string> | null>(null);
