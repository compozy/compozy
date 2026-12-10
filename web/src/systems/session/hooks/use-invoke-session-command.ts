import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { invokeSessionCommand } from "../adapters/session-command-api";
import { invalidateSessionLiveQueries } from "../lib/session-query-invalidation";
import type { SessionCommandInvokeReceipt, SessionCommandInvokeRequest } from "../types";

export interface InvokeSessionCommandVariables {
  name: string;
  request: SessionCommandInvokeRequest;
}

/**
 * Admits one agent command through the catalog. The 202 receipt means
 * "accepted"; a refusal keeps the daemon's code and message, and the operator's
 * text never falls back to a plain prompt. Settling rereads the live session so
 * a turn started by the command reaches the thread.
 */
export function useInvokeSessionCommand(workspaceId: string, sessionId: string) {
  const computerId = useCurrentComputerId();
  const queryClient = useQueryClient();

  return useMutation<SessionCommandInvokeReceipt, Error, InvokeSessionCommandVariables>({
    mutationFn: ({ name, request }) =>
      invokeSessionCommand(workspaceId, sessionId, name, request, undefined, computerId),
    onSettled: () => invalidateSessionLiveQueries(queryClient, workspaceId, sessionId, computerId),
  });
}
