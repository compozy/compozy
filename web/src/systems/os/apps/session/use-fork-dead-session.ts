import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { toast } from "@compozy/ui";

import { useCreateSession, type SessionPayload } from "@/systems/session";

/** A dead session continues as a recovery fork of itself. */
export function useForkDeadSession(
  session: SessionPayload,
  sessionId: string,
  workspaceId: string,
  onForked: (forked: SessionPayload) => void
) {
  const computerId = useCurrentComputerId(session.computerId);
  const remote = isRemoteComputerId(computerId);
  const forkSession = useCreateSession();
  const fork = () => {
    forkSession.mutate(
      {
        agent_name: session.agent_name,
        parent_session_id: sessionId,
        lineage_kind: "recovery",
        workspace: workspaceId,
        ...(remote ? { computerId, profile: session.profile_name } : {}),
      },
      {
        onError: error => {
          toast.error(error instanceof Error ? error.message : "Failed to fork session.");
        },
        onSuccess: forked => onForked(remote ? { ...forked, computerId } : forked),
      }
    );
  };
  return { fork, isForking: forkSession.isPending };
}
