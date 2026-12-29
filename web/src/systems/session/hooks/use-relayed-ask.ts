import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import type { SessionPendingInteraction } from "../types";
import { usePendingPermission } from "./use-pending-permission";
import { usePermissionAsk } from "./use-permission-ask";
import { useSession } from "./use-sessions";

/** One relayed ask with the session that asked, which owns the request and gets the answer. */
export function useRelayedAsk(ask: SessionPendingInteraction, workspaceId: string) {
  const computerId = useCurrentComputerId();
  const { data: session } = useSession(ask.session_id);
  const canDecide = !!session || !isRemoteComputerId(computerId);
  const owner = session ? (session.workspace_id ?? "") : workspaceId;
  const asked = usePermissionAsk(usePendingPermission(ask, owner, canDecide));
  return { ...asked, session, canDecide, workspaceId: owner };
}
