import { toast } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { BrowserNeedsYouCard, type BrowserScope } from "@/systems/browser";
import { useProfileReadScopeParams } from "@/systems/profiles";
import { useOpenSessionBrowser } from "@/systems/session/hooks/use-open-session-browser";
import { useSessionPendingSignIns } from "@/systems/session/hooks/use-session-pending-sign-ins";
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
  const openBrowser = useOpenSessionBrowser(scope, session.id);
  const agentName = session.name?.trim() || session.agent_name;
  const { appearance } = useAgentIdentityView(session.agent_name, {
    computerId: scope.computerId,
    workspace: session.workspace_id,
    profile: session.profile_name,
  });
  const { pending, resolve } = useSessionPendingSignIns({
    scope,
    sessionId: ask.session_id,
    agentName,
    enabled,
  });
  const request = pending.find(item => item.id === ask.provider_request_id);
  return (
    <BrowserNeedsYouCard
      request={{
        id: ask.provider_request_id,
        sessionId: ask.session_id,
        agentName,
        url: request?.url ?? "",
        reason: request?.reason || ask.description || ask.title || "",
        expiresAt: request?.expiresAt ?? ask.expires_at ?? undefined,
        outcome: "pending",
      }}
      appearance={appearance}
      countLabel={countLabel}
      readOnly={!enabled || !openBrowser}
      pending={!request || resolve.isPending}
      onOpenTab={() => {
        if (request) openBrowser?.(request.tabId);
      }}
      onDecline={() => {
        if (!request) return;
        resolve.mutate(
          { tabId: request.tabId, requestId: request.id, outcome: "canceled" },
          { onSuccess: onResolved, onError: error => toast.error(error.message) }
        );
      }}
    />
  );
}
