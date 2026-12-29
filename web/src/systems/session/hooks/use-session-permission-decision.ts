import type { PermissionRequest } from "@compozy/client-core";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useSelector, useStore } from "@xstate/store-react";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent } from "react";

import { approveSession, type PermissionDecision } from "../adapters/session-api";
import { sessionExpiredInteractionsOptions } from "../lib/query-options";
import { permissionOccurrenceKey } from "../lib/session-pending-interactions";
import { createSessionPermissionDecisionLogic } from "./session-permission-decision-store";

const sessionPermissionDecisionLogic = createSessionPermissionDecisionLogic();

interface UseSessionPermissionDecisionOptions {
  workspaceId: string;
  sessionId: string;
  permission: PermissionRequest;
  /** Computer of the session. Absent: the computer of the window. */
  computerId?: ComputerId;
  /** Runs once the daemon has accepted the decision, never before. */
  onResolved?: (decision: PermissionDecision) => void;
}

export function useSessionPermissionDecision({
  workspaceId,
  sessionId,
  permission,
  computerId: ownerComputerId,
  onResolved,
}: UseSessionPermissionDecisionOptions) {
  const computerId = useCurrentComputerId(ownerComputerId);
  const store = useStore(sessionPermissionDecisionLogic);
  const queryClient = useQueryClient();
  const state = useSelector(store, snapshot => snapshot.context);
  const permissionKey = permissionOccurrenceKey(permission);
  const isCurrentPermission = state.permissionKey === permissionKey;
  const handleResolved = useEffectEvent(({ decision }: { decision: PermissionDecision }) =>
    onResolved?.(decision)
  );

  useEffect(() => {
    const resolved = store.on("resolutionAccepted", handleResolved);
    const unavailable = store.on("permissionUnavailable", () => {
      void queryClient.invalidateQueries({
        queryKey: sessionExpiredInteractionsOptions(workspaceId, sessionId, { computerId })
          .queryKey,
      });
    });
    return () => {
      resolved.unsubscribe();
      unavailable.unsubscribe();
    };
  }, [store, queryClient, workspaceId, sessionId, computerId]);

  const decide = (decision: PermissionDecision) =>
    store.trigger.decisionSubmitted({
      decision,
      permission,
      permissionKey,
      sessionId,
      workspaceId,
      execute: input => {
        const body = {
          request_id: input.permission.requestId,
          turn_id: input.permission.turnId ?? "",
          decision: input.decision,
        };
        return isRemoteComputerId(computerId)
          ? approveSession(input.workspaceId, input.sessionId, body, undefined, computerId)
          : approveSession(input.workspaceId, input.sessionId, body);
      },
    });

  return {
    decide,
    isResolved: isCurrentPermission && state.phase === "resolved",
    isUnavailable: isCurrentPermission && state.phase === "unavailable",
    isSubmitting: isCurrentPermission && state.phase === "submitting",
  };
}
