import { toast } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  BrowserNeedsYouCard,
  useBrowserLoginRequests,
  useBrowserTabs,
  type BrowserScope,
} from "@/systems/browser";
import { useProfileReadScopeParams } from "@/systems/profiles";
import { useOpenSessionBrowser } from "@/systems/session/hooks/use-open-session-browser";
import type { SessionPayload, SessionPendingInteraction } from "@/systems/session/types";

/**
 * A browser sign-in of a bound session. The daemon publishes it with the clarification kind, but
 * no clarification exists for it, so the card reads the ask itself. The page comes from the
 * Browser: until it is known, the card shows who asks and why, and its actions wait.
 */
export function AttentionSignIn({
  ask,
  session,
  countLabel,
  onResolved,
}: {
  ask: SessionPendingInteraction;
  session: SessionPayload;
  countLabel: string | null;
  onResolved: () => void;
}) {
  const scope: BrowserScope = {
    workspaceId: session.workspace_id ?? "",
    computerId: useCurrentComputerId(),
    profile: session.profile_name,
  };
  const enabled = !useProfileReadScopeParams().all_profiles;
  const openBrowser = useOpenSessionBrowser(scope);
  const { tabs } = useBrowserTabs(scope, enabled);
  const { requests, resolve } = useBrowserLoginRequests(
    scope,
    enabled ? tabs.filter(tab => tab.control.login_req_id === ask.provider_request_id) : []
  );
  const request = requests.find(item => item.request_id === ask.provider_request_id);
  return (
    <BrowserNeedsYouCard
      request={{
        id: ask.provider_request_id,
        sessionId: ask.session_id,
        agentName: session.name?.trim() || session.agent_name,
        url: request?.url ?? "",
        reason: request?.reason || ask.description || ask.title || "",
        expiresAt: request?.deadline_at ?? ask.expires_at ?? undefined,
        outcome: "pending",
      }}
      countLabel={countLabel}
      readOnly={!enabled || !openBrowser}
      pending={!request || resolve.isPending}
      onOpenTab={() => {
        if (request) openBrowser?.(request.tab_id);
      }}
      onDecline={() => {
        if (!request) return;
        resolve.mutate(
          { tabId: request.tab_id, requestId: request.request_id, outcome: "canceled" },
          { onSuccess: onResolved, onError: error => toast.error(error.message) }
        );
      }}
    />
  );
}
