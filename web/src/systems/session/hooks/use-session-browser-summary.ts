import { useBrowserLoginRequests, useBrowserTabs } from "@/systems/browser";
import { useProfileReadScopeParams } from "@/systems/profiles";

import type { SessionBrowserSummary } from "../lib/session-browser-summary";
import type { SessionBrowserProps } from "./use-session-browser-actions";

/**
 * The session header's reading of its Browser. The current tab payload does not name the session
 * that owns a tab, so the count stays unknown instead of counting pages of other sessions.
 */
export function useSessionBrowserSummary({
  scope,
  sessionId,
  agentName,
}: SessionBrowserProps & { agentName: string }): SessionBrowserSummary {
  const enabled = !useProfileReadScopeParams().all_profiles;
  const { tabs, isError } = useBrowserTabs(scope, enabled);
  const { requests } = useBrowserLoginRequests(scope, enabled ? tabs : []);
  const waits = requests.some(
    request => request.status === "pending" && request.session_id === sessionId
  );
  return {
    count: null,
    waiting: waits ? [agentName] : [],
    acting: [],
    audible: false,
    unavailable: enabled && isError,
  };
}
