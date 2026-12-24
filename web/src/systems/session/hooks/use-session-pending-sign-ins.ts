import {
  useBrowserLoginRequests,
  useBrowserPendingLogins,
  useBrowserTabs,
  type BrowserScope,
  type BrowserSignInRequest,
} from "@/systems/browser";

/** A sign-in that waits for the operator, from a session or from one of its subagents. */
export interface PendingSignIn extends Omit<BrowserSignInRequest, "outcome" | "completedBy"> {
  tabId: string;
  expiresAt: string;
}

/**
 * The sign-ins that wait for one session tree. A remote computer on an older release cannot list
 * them, so there the open pages say which requests exist, and only those of the session itself.
 */
export function useSessionPendingSignIns({
  scope,
  sessionId,
  agentName,
  enabled,
}: {
  scope: BrowserScope;
  sessionId: string;
  /** Names an agent that the daemon does not name. */
  agentName: string;
  enabled: boolean;
}) {
  const { requests, error } = useBrowserPendingLogins(scope, sessionId, { enabled });
  const unlisted = enabled && Boolean(error) && requests.length === 0;
  const { tabs } = useBrowserTabs(scope, unlisted);
  const { requests: read, resolve } = useBrowserLoginRequests(scope, unlisted ? tabs : []);
  const listed = requests.map((item): PendingSignIn => ({
    id: item.request_id,
    tabId: item.tab_id,
    sessionId: item.session_id,
    agentName: item.agent.label || agentName,
    url: item.tab.url,
    reason: item.reason,
    expiresAt: item.deadline_at,
    browserProfile: item.tab.browser_profile,
    loginImport: item.login_import,
  }));
  const own = read.flatMap((item): PendingSignIn[] =>
    item.status === "pending" && item.session_id === sessionId
      ? [
          {
            id: item.request_id,
            tabId: item.tab_id,
            sessionId: item.session_id,
            agentName,
            url: item.url,
            reason: item.reason,
            expiresAt: item.deadline_at,
          },
        ]
      : []
  );
  return { pending: enabled ? (unlisted ? own : listed) : [], resolve };
}
