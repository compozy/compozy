import { createContext } from "react";

/**
 * True inside a host that renders the session's right region, so the Questions panel can open
 * there. A drawer or embedded thread without that region keeps the questionnaire in its dock.
 */
export const SessionQuestionsPanelContext = createContext(false);
