import { withSessionComputer } from "../lib/session-row-ref";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { setSessionRuntime, SessionApiError } from "../adapters/session-api";
import { sessionKeys } from "../lib/query-keys";
import {
  invalidateSessionByIdReads,
  invalidateWorkspaceSessionCatalog,
} from "../lib/session-query-invalidation";
import type { SetSessionRuntimeRequest } from "../types";

export interface SetSessionRuntimeVariables {
  id: string;
  request: SetSessionRuntimeRequest;
  signal: AbortSignal;
}

/** Persists next-prompt runtime intent and reconciles the exact session cache. */
export function useSetSessionRuntime(
  workspaceId: string,
  computerId?: ComputerId,
  profile?: string
) {
  const queryClient = useQueryClient();

  const keys = sessionKeys.forComputer(computerId);

  return useMutation({
    mutationFn: ({ id, request, signal }: SetSessionRuntimeVariables) => {
      if (profile) return setSessionRuntime(workspaceId, id, request, signal, computerId, profile);
      return isRemoteComputerId(computerId)
        ? setSessionRuntime(workspaceId, id, request, signal, computerId)
        : setSessionRuntime(workspaceId, id, request, signal);
    },
    onSuccess: (session, variables) => {
      if (variables.signal.aborted) return;
      queryClient.setQueryData(
        keys.detail(workspaceId, session.id),
        withSessionComputer(session, computerId)
      );
      void invalidateSessionByIdReads(queryClient, session.id, { computerId });
      void invalidateWorkspaceSessionCatalog(queryClient, workspaceId, computerId);
    },
    onError: (error, variables) => {
      if (variables.signal.aborted) return;
      if (error instanceof SessionApiError && error.status === 409) {
        void invalidateSessionByIdReads(queryClient, variables.id, { computerId });
        void queryClient.invalidateQueries({
          queryKey: keys.detail(workspaceId, variables.id),
        });
      }
    },
  });
}
