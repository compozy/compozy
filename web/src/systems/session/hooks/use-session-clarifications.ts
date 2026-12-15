import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useMutation, useMutationState, useQuery, useQueryClient } from "@tanstack/react-query";

import { answerSessionClarification } from "../adapters/session-clarification-api";
import { sessionClarificationsOptions } from "../lib/query-options";
import { sessionKeys } from "../lib/query-keys";
import type { AnswerClarificationBody, AnswerClarificationResult } from "../types";

/** Read the live pending clarification projection for one session. */
export function useSessionClarifications(
  workspaceId: string,
  id: string,
  options: { enabled?: boolean; refetchInterval?: number | false } = {}
) {
  return useQuery({
    ...sessionClarificationsOptions(
      workspaceId,
      id,
      options.enabled ?? true,
      useCurrentComputerId()
    ),
    refetchInterval: options.refetchInterval ?? false,
  });
}

export interface AnswerClarificationVariables {
  requestId: string;
  body: AnswerClarificationBody;
}

/** The dock and panel can mount independently during the same send or retry. */
export function useClarificationSubmission(workspaceId: string, id: string, requestId: string) {
  const queryClient = useQueryClient();
  const keys = sessionKeys.forComputer(useCurrentComputerId());
  const filters = { mutationKey: keys.clarifications(workspaceId, id), exact: true };
  const submissions = useMutationState({
    filters,
    select: ({ state }) => {
      const variables = state.variables as AnswerClarificationVariables | undefined;
      return {
        requestId: variables?.requestId,
        kind: variables?.body.cancel ? ("cancel" as const) : ("answer" as const),
        pending: state.status === "pending",
        error: state.error,
      };
    },
  });
  const latest = submissions.findLast(submission => submission.requestId === requestId);
  return {
    pending: latest?.pending ?? false,
    kind: latest?.kind ?? null,
    error: latest?.error,
    // Read the cache at click time too, before React has rendered the disabled controls.
    isSending: () =>
      queryClient.isMutating({
        ...filters,
        predicate: ({ state }) =>
          (state.variables as AnswerClarificationVariables | undefined)?.requestId === requestId,
      }) > 0,
  };
}

/**
 * Resolve one live clarification and reconcile the exact owner keys. Invalidation runs in
 * `onSettled` so the pending list and its durable transcript receipt re-read on both success and
 * terminal-gone (409/404) races.
 */
export function useAnswerSessionClarification(workspaceId: string, id: string) {
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const keys = sessionKeys.forComputer(computerId);
  return useMutation<AnswerClarificationResult, Error, AnswerClarificationVariables>({
    mutationKey: keys.clarifications(workspaceId, id),
    mutationFn: ({ requestId, body }) =>
      answerSessionClarification(workspaceId, id, requestId, body, undefined, computerId),
    onSettled: () => {
      void queryClient.invalidateQueries({
        queryKey: keys.clarifications(workspaceId, id),
        exact: true,
      });
      void queryClient.invalidateQueries({
        queryKey: keys.transcript(workspaceId, id),
        exact: true,
      });
    },
  });
}
