import { useBrowserHomeSummary, useBrowserHomeTabs } from "@/systems/browser";
import { useProfileReadScopeParams } from "@/systems/profiles";

import type { SessionBrowserSummary } from "../lib/session-browser-summary";
import type { SessionBrowserProps } from "./use-session-browser-actions";
import { useSessionPendingSignIns } from "./use-session-pending-sign-ins";

/** The session header's reading of its Browser, which subagents share with their parent. */
export function useSessionBrowserSummary({
  scope,
  sessionId,
  agentName,
  shownTabId,
}: SessionBrowserProps & {
  agentName: string;
  /** The page on screen beside the session. Its sound needs no mark. */
  shownTabId?: string | null;
}): SessionBrowserSummary {
  const enabled = !useProfileReadScopeParams().all_profiles;
  const { count, error, acting, needs } = useBrowserHomeSummary(scope, sessionId, { enabled });
  const { tabs } = useBrowserHomeTabs(scope, sessionId, { enabled });
  const { pending } = useSessionPendingSignIns({ scope, sessionId, agentName, enabled });
  const waiting = new Map(pending.map(item => [item.sessionId, item.agentName]));
  // A computer on an older release names no home, so its answer holds the pages of every session.
  const counted = tabs.every(tab => tab.home_session_id);
  return {
    count: enabled && counted ? (count ?? null) : null,
    waiting: [...waiting.values()],
    needs: counted ? needs.filter(need => need !== "sign_in") : [],
    acting: acting.flatMap(agent =>
      waiting.has(agent.session_id) ? [] : [agent.label || agentName]
    ),
    audible:
      counted && tabs.some(tab => tab.audible && !tab.muted && tab.tab_id !== (shownTabId ?? "")),
    unavailable: enabled && Boolean(error),
  };
}
