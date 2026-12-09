import {
  type SessionOriginContextValue,
  type SessionPayload,
  sessionInheritedView,
  useSessionDeriveHost,
  useSessionOrigin,
} from "@/systems/session";

import { useSubagentOrigin } from "@/systems/session/hooks/use-subagent-origin";
import { isRemoteComputerId } from "@/lib/computer-scope";

import { useAttentionJump } from "../../hooks/use-attention-jump";

/**
 * Continue/Fork/origin wiring for one session window. New window lands through the
 * attention jump (`userOpen`, which focuses a window the child already owns);
 * the window content adds This window (the sidebar's in-place retarget). The
 * origin link opens the source the same way a notification would.
 */
export function useSessionWindowDerive({
  session,
  workspaceId,
}: {
  session: SessionPayload;
  workspaceId: string;
}) {
  const jump = useAttentionJump();
  const deriveHost = useSessionDeriveHost({ workspaceId, currentSession: session });
  const origin = useSessionOrigin(session, workspaceId);
  const subagentOrigin = useSubagentOrigin(session, workspaceId);

  // New window keeps the source visible, so the child splits beside it rather
  // than joining its frame as a tab (the default for other opens).
  const openInNewWindow = (child: SessionPayload) =>
    jump({
      sessionId: child.id,
      agentName: child.agent_name,
      workspaceId: child.workspace_id?.trim() || workspaceId,
      placement: "split",
      ...(isRemoteComputerId(child.computerId) ? { computerId: child.computerId } : {}),
    });
  const onOpenOriginSource = (sessionId: string) =>
    jump({
      sessionId,
      workspaceId,
      ...(isRemoteComputerId(session.computerId) ? { computerId: session.computerId } : {}),
    });
  const inherited = sessionInheritedView(session, workspaceId);
  // A moved copy has no origin divider, only the earlier conversation it carried.
  const originContext: SessionOriginContextValue | null =
    origin || inherited
      ? { origin: origin ?? null, onOpenSource: onOpenOriginSource, inherited }
      : null;

  return {
    deriveHost,
    openInNewWindow,
    origin,
    originContext,
    onOpenOriginSource,
    subagentOrigin,
  };
}
