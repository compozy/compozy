import { createContext } from "react";

import type { SessionListMessageStatus } from "../hooks/use-session-list-messages";

/**
 * What the messages add to the text of the list. The words for "no session matches" wait for them:
 * the titles alone cannot say it while a message can still have the text.
 */
export const SessionListMessageStatusContext = createContext<SessionListMessageStatus>("off");
