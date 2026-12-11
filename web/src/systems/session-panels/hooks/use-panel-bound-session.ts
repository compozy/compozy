// Deep import: the session barrel reaches this system through the window, so a barrel edge here
// would close a cycle.
import { useSession } from "@/systems/session/hooks/use-sessions";

import { panelBoundSession, type PanelBoundSession } from "../lib/panel-bound-session";

/**
 * One session-bound row's session, live from the session read model. A row mounts only while it
 * is in view, so a long list resolves its bindings lazily.
 */
export function usePanelBoundSession(
  sessionId: string,
  workspaceId: string | undefined
): PanelBoundSession {
  return panelBoundSession(useSession(sessionId), workspaceId, sessionId);
}
