import * as m from "@compozy/i18n/messages/session_status";
import type { SessionPayload } from "../types";

/** USW `_uiux.md` S5: the grant's plain description, shown on hover and to assistive tech. */
export const SESSION_UNRESTRICTED_COPY = {
  get label() {
    return m.session_status_unrestricted();
  },
  get tooltip() {
    return m.session_status_this_agent_can_read_and_change_every_project();
  },
} as const;

/** The session runs with the agent's `unrestricted` workspace grant (immutable per session). */
export function sessionIsUnrestricted(
  session: Pick<SessionPayload, "effective_workspace_access">
): boolean {
  return session.effective_workspace_access === "unrestricted";
}
