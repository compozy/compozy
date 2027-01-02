import { createContext } from "react";

/**
 * Goes to a report of the open conversation. `null` where its window belongs to another
 * conversation, such as a side chat: the line of a run simply has no link there.
 */
export const SessionReportJumpContext = createContext<((reportId: string) => void) | null>(null);
