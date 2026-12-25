import { createContext } from "react";

export const EMPTY_HIDDEN_REPORTS: ReadonlySet<string> = new Set();

export const SessionHiddenReportsContext = createContext<ReadonlySet<string>>(EMPTY_HIDDEN_REPORTS);
