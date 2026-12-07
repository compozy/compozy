import { createContext } from "react";

import type { SessionSubagentActionsModel } from "../hooks/use-session-subagent-actions";

/**
 * The rail's subagent verbs, provided once by the session list above its
 * threads so a confirmation survives the branch — and the dialog host — whose
 * row opened it. A branch supplies each row's scope. Absent (null) where no
 * stable host owns the dialogs: the row's menu then offers Copy only.
 */
export type SessionSubagentActions = Pick<
  SessionSubagentActionsModel,
  "openDelete" | "stop" | "openRename" | "act"
>;

export const SessionSubagentActionsContext = createContext<SessionSubagentActions | null>(null);
