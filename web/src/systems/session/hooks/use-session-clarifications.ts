import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  type MutationFilters,
  useMutation,
  useMutationState,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { answerSessionClarification } from "@/systems/session/adapters/session-clarification-api";
import { sessionClarificationsOptions } from "@/systems/session/lib/query-options";
import { sessionKeys } from "@/systems/session/lib/query-keys";
import type { AnswerClarificationBody, AnswerClarificationResult } from "@/systems/session/types";

/**
 * Read the live pending clarification projection for one session. Each hook of this file takes the
 * computer of the session; absent, it is the computer of the window.
 */
export function useSessionClarifications(
  workspaceId: string,
  id: string,
  options: {
    enabled?: boolean;
    refetchInterval?: number | false;
    computerId?: ComputerId;
  } = {}
) {
  return useQuery({
    ...sessionClarificationsOptions(
      workspaceId,
      id,
      options.enabled ?? true,
      useCurrentComputerId(options.computerId)
    ),
    refetchInterval: options.refetchInterval ?? false,
  });
}

export interface AnswerClarificationVariables {
  requestId: string;
  body: AnswerClarificationBody;
}

function submissionFilters(mutationKey: readonly unknown[], requestId: string): MutationFilters {
  return {
    mutationKey,
    exact: true,
    predicate: ({ state }) =>
      (state.variables as AnswerClarificationVariables | undefined)?.requestId === requestId,
  };
}

/** Read the cache at send time, before disabled controls have necessarily rendered. */
export function useClarificationSendGuard(
  workspaceId: string,
  id: string,
  computerId?: ComputerId
) {
  const queryClient = useQueryClient();
  const keys = sessionKeys.forComputer(useCurrentComputerId(computerId));
  const key = keys.clarifications(workspaceId, id);
  return (requestId: string) => queryClient.isMutating(submissionFilters(key, requestId)) > 0;
}

/** The dock and panel can mount independently during the same send or retry. */
export function useClarificationSubmission(
  workspaceId: string,
  id: string,
  requestId: string,
  computerId?: ComputerId
) {
  const keys = sessionKeys.forComputer(useCurrentComputerId(computerId));
  const key = keys.clarifications(workspaceId, id);
  const submissions = useMutationState({
    filters: submissionFilters(key, requestId),
    select: ({ state }) => {
      const variables = state.variables as AnswerClarificationVariables | undefined;
      return {
        kind: variables?.body.cancel ? ("cancel" as const) : ("answer" as const),
        pending: state.status === "pending",
        error: state.error,
      };
    },
  });
  // A completed request cannot unlock an older in-flight write. Once all writes finish, a
  // successful retry supersedes earlier failures, and a failed retry owns the error message.
  const active = submissions.find(submission => submission.pending);
  const latest = active ?? submissions.at(-1);
  return {
    pending: Boolean(active),
    kind: latest?.kind ?? null,
    error: latest?.error,
  };
}

/**
 * Resolve one live clarification and reconcile the exact owner keys. Invalidation runs in
 * `onSettled` so the pending list and its durable transcript receipt re-read on both success and
 * terminal-gone (409/404) races.
 */
export function useAnswerSessionClarification(
  workspaceId: string,
  id: string,
  ownerComputerId?: ComputerId
) {
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId(ownerComputerId);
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
