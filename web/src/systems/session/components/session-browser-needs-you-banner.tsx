import { useProfileReadScopeParams } from "@/systems/profiles";

import { useOpenSessionBrowser } from "../hooks/use-open-session-browser";
import { useSessionSignInRequests } from "../hooks/use-session-sign-in-requests";
import type { SessionBrowserProps } from "./session-browser-actions";
import { SessionSignInList } from "./session-sign-in-list";

/** Shows the sign-in requests of the session and its subagents in its conversation. */
export function SessionBrowserNeedsYouBanner({
  scope,
  sessionId,
  homeSessionId = sessionId,
  readOnly,
  agentName,
}: SessionBrowserProps & { agentName: string }) {
  const openBrowser = useOpenSessionBrowser(scope, homeSessionId);
  const enabled = !useProfileReadScopeParams().all_profiles && Boolean(openBrowser);
  const { items, decline, dismiss } = useSessionSignInRequests({
    scope,
    sessionId,
    agentName,
    enabled,
  });
  if (!openBrowser || !enabled) return null;
  return (
    <SessionSignInList
      items={items}
      readOnly={readOnly}
      onOpenTab={item => openBrowser(item.tabId)}
      onDecline={decline}
      onDismiss={dismiss}
    />
  );
}
