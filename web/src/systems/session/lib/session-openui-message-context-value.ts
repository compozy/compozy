import { createContext } from "react";

import type { SessionOpenUIMessage } from "./session-openui";

/** The `openui` fence data of the assistant message being rendered; `null` outside one. */
export const SessionOpenUIMessageContext = createContext<SessionOpenUIMessage | null>(null);
