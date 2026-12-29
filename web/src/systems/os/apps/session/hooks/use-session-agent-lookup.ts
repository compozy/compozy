import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { useRef } from "react";

import { notifyUser } from "@/lib/user-feedback";
import { sessionDetailOptions, type SessionListTarget } from "@/systems/session";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";

/**
 * Gives `open` the agent of a session, which its route needs. A rolled-up linked-work item names
 * only its child session: the child's agent is read, so it still opens in this window's drawer
 * rather than in another window. The latest open wins: a slower lookup never replaces a later
 * choice.
 */
export function useSessionAgentLookup() {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const openRequest = useRef(0);

  return (session: SessionListTarget, open: (agentName: string) => void) => {
    const request = ++openRequest.current;
    if (session.agent_name.trim()) {
      open(session.agent_name);
      return;
    }
    const selector = workspaceSelectorForScope(ownerDataScope(session.workspace_id ?? ""));
    void queryClient
      .ensureQueryData(sessionDetailOptions(selector, session.id, session.computerId))
      .then(child => {
        if (request === openRequest.current) open(child.agent_name);
      })
      .catch(() => {
        if (request !== openRequest.current) return;
        notifyUser({
          message: m.shell_apps_couldnt_open_this_session_try_again({}, { locale }),
          tone: "error",
        });
      });
  };
}
