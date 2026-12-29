import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useProfileReadScopeParams } from "@/systems/profiles";
import { useMarkSessionSeen } from "../../hooks/use-mark-session-seen";
import { sessionScopedDetailOptions } from "../../lib/query-options";
import { canMarkSeen } from "../../lib/session-seen";
import { SessionSeenButton } from "../session-seen-button";
import type { SubagentView } from "./types";

export function SubagentSeenAction({
  subagent,
  computerId,
}: {
  subagent: SubagentView;
  computerId?: ComputerId;
}) {
  if (subagent.origin !== "delegated" || !subagent.child_session_id || !canMarkSeen(subagent))
    return null;
  return <ChildSeenAction sessionId={subagent.child_session_id} computer={computerId} />;
}

// Resolve the owner only on demand. A transcript can show hundreds of children.
function ChildSeenAction({ sessionId, computer }: { sessionId: string; computer?: ComputerId }) {
  const client = useQueryClient();
  const computerId = useCurrentComputerId(computer);
  const scope = useProfileReadScopeParams();
  const mark = useMarkSessionSeen();
  // react-doctor-disable-next-line react-doctor/query-mutation-missing-invalidation -- useMarkSessionSeen updates and invalidates every affected query.
  const action = useMutation({
    mutationFn: async () => {
      const child = await client.fetchQuery(
        sessionScopedDetailOptions(
          sessionId,
          isRemoteComputerId(computerId) ? { all_profiles: true } : scope,
          { computerId }
        )
      );
      return mark.mutateAsync({ ...child, computerId });
    },
    onError: error => {
      toast.error(error.message);
    },
  });
  return <SessionSeenButton disabled={action.isPending} onClick={() => action.mutate()} />;
}
