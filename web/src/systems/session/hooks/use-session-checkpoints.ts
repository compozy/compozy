import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";

import {
  recoverCheckoutRewind,
  type RecoverCheckoutRewindResponse,
} from "../adapters/session-rewind-api";
import { sessionKeys } from "../lib/query-keys";
import { sessionCheckpointsOptions, sessionRewindPreviewOptions } from "../lib/query-options";

export interface UseSessionCheckpointsOptions {
  query?: string;
  limit?: number;
  profile?: string;
  enabled?: boolean;
}

/**
 * Reverse-chronological checkpoint list with server-side full-prompt search (`q`)
 * and cursor pagination (`_dx.md` §1, `_uiux.md` S3).
 */
export function useSessionCheckpoints(
  workspaceId: string,
  sessionId: string,
  options: UseSessionCheckpointsOptions = {}
) {
  const computerId = useCurrentComputerId();
  return useInfiniteQuery(
    sessionCheckpointsOptions(workspaceId, sessionId, {
      ...options,
      computerId,
    })
  );
}

export interface UseSessionRewindPreviewOptions {
  filesLimit?: number;
  profile?: string;
  enabled?: boolean;
}

/**
 * Fetches exact conversation and file restore impact before committing a rewind.
 */
export function useSessionRewindPreview(
  workspaceId: string,
  sessionId: string,
  messageId: string,
  options: UseSessionRewindPreviewOptions = {}
) {
  const computerId = useCurrentComputerId();
  return useQuery(
    sessionRewindPreviewOptions(workspaceId, sessionId, messageId, {
      ...options,
      computerId,
    })
  );
}

/**
 * Acknowledges an interrupted checkout recovery block so file restores can resume.
 */
export function useRecoverCheckoutRewind(workspaceId: string, sessionId: string, profile?: string) {
  const computerId = useCurrentComputerId();
  const keys = sessionKeys.forComputer(computerId);
  const queryClient = useQueryClient();

  return useMutation<
    RecoverCheckoutRewindResponse,
    Error,
    { checkoutRoot: string; recoveryToken: string }
  >({
    mutationFn: ({ checkoutRoot, recoveryToken }) => {
      const controller = new AbortController();
      return isRemoteComputerId(computerId)
        ? recoverCheckoutRewind(
            workspaceId,
            { checkout_root: checkoutRoot, acknowledge: true, recovery_token: recoveryToken },
            controller.signal,
            computerId,
            profile
          )
        : recoverCheckoutRewind(
            workspaceId,
            { checkout_root: checkoutRoot, acknowledge: true, recovery_token: recoveryToken },
            controller.signal,
            undefined,
            profile
          );
    },
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: keys.checkpointsRoot(workspaceId, sessionId) }),
        queryClient.invalidateQueries({ queryKey: keys.rewindPreviewRoot(workspaceId, sessionId) }),
      ]);
    },
  });
}
