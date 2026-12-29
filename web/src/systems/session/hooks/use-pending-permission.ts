import { pendingInteractionPermission, type PermissionRequest } from "@compozy/client-core";
import { useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { sessionPendingPermissionOptions } from "../lib/session-pending-permission-options";
import type { SessionPendingInteraction } from "../types";

/**
 * The request of another session's pending permission. The row shows at once. When it hides a part
 * of the action, the request stays incomplete until the transcript of that session gives the rest.
 */
export function usePendingPermission(
  ask: SessionPendingInteraction,
  workspaceId: string,
  enabled = true
): PermissionRequest {
  const computerId = useCurrentComputerId();
  const projected = pendingInteractionPermission(ask);
  const { data: loaded } = useQuery(
    sessionPendingPermissionOptions(
      workspaceId,
      ask,
      enabled && projected.incomplete !== undefined,
      computerId
    )
  );
  if (!projected.incomplete || !loaded) return projected;
  // The row has no time. Without it here too, a decision in progress stays with its request.
  return { ...loaded, timestamp: undefined };
}
