import { useAgentIdentityResolverView } from "@/systems/agent/hooks/use-agent-identity-view";
import { BrowserSignInCard } from "@/systems/browser";
import { useProfileReadScopeParams } from "@/systems/profiles";

import { useOpenSessionBrowser } from "../hooks/use-open-session-browser";
import { useSessionSignInRequests } from "../hooks/use-session-sign-in-requests";
import { useSessionSubagents } from "../hooks/use-session-subagents";
import type { SessionBrowserProps } from "./session-browser-actions";
import { SessionSignInList } from "./session-sign-in-list";

/** Shows the sign-in requests of the session and its subagents in its conversation. */
export function SessionBrowserNeedsYouBanner({
  scope,
  sessionId,
  homeSessionId = sessionId,
  readOnly,
  agentName,
}: SessionBrowserProps & {
  /** The slug of the agent of the session. */
  agentName: string;
}) {
  const openBrowser = useOpenSessionBrowser(scope, homeSessionId);
  const enabled = !useProfileReadScopeParams().all_profiles && Boolean(openBrowser);
  const { items, decline, dismiss } = useSessionSignInRequests({
    scope,
    sessionId,
    agentName,
    enabled,
  });
  const identityOf = useAgentIdentityResolverView({
    computerId: scope.computerId,
    workspace: scope.workspaceId,
    profile: scope.profile,
  });
  // The conversation already reads this roster, and it says which agent runs in each subagent.
  const { subagents } = useSessionSubagents(scope.workspaceId, sessionId, {
    computerId: scope.computerId,
    enabled: items.some(({ request }) => request.sessionId !== sessionId),
  });
  const appearanceOf = (asking: string) => {
    const slug =
      asking === sessionId
        ? agentName
        : subagents.find(item => item.child_session_id === asking)?.runtime.agent;
    return slug ? identityOf(slug).appearance : undefined;
  };
  if (!openBrowser || !enabled) return null;
  return (
    <SessionSignInList
      items={items}
      readOnly={readOnly}
      appearanceOf={appearanceOf}
      renderCard={({ tabId }, card) => <BrowserSignInCard scope={scope} tabId={tabId} {...card} />}
      onOpenTab={item => openBrowser(item.tabId)}
      onDecline={decline}
      onDismiss={dismiss}
    />
  );
}
