import type { SessionLifecycleActionHandlers } from "@/systems/session/hooks/use-session-lifecycle-actions";
import { useSessionAgentLabelOf } from "@/systems/session/hooks/use-session-display-title";
import { sessionMenuTree } from "@/systems/session/lib/session-menu-tree";
import type { SessionPayload } from "@/systems/session/types";

/** The pure session menu tree for a draft row, without the live query hooks of the real menus. */
export function useDraftMenuNodes(
  session: SessionPayload,
  actions: SessionLifecycleActionHandlers,
  testIdPrefix: string
) {
  const agentLabelOf = useSessionAgentLabelOf({
    workspace: session.workspace_id,
    profile: session.profile_name,
  });
  return sessionMenuTree({
    session,
    actions,
    agentLabelOf,
    testIdPrefix,
    onCopy: () => undefined,
  });
}
