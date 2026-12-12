import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useSelector } from "@xstate/store-react";
import { sessionStore } from "../stores/session-store";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import {
  cancelQueuedSessionPrompt,
  clearSessionInputs,
  promoteSessionInputToSteer,
  replaceSessionInput,
} from "../adapters/session-api";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import { sessionKeys } from "../lib/query-keys";
import { sessionInputsOptions } from "../lib/query-options";
import { withCachedInputs } from "../lib/queued-prompt";
import type {
  PromoteSessionInputRequest,
  ReplaceSessionInputRequest,
  SessionInputClearResponse,
  SessionInputPayload,
  SessionInputsResponse,
  SessionPromptPayload,
  SessionState,
} from "../types";

export function useSessionInputs(
  workspaceId: string,
  sessionId: string,
  options: { enabled?: boolean; sessionState?: SessionState; refetchInterval?: number } = {}
) {
  const computerId = useCurrentComputerId();
  const key = sessionRowKeyFor({ id: sessionId, computerId });
  const suspended = useSelector(
    sessionStore,
    snapshot => (snapshot.context.liveTailSuppressions[key] ?? 0) > 0
  );
  return useQuery(
    sessionInputsOptions(workspaceId, sessionId, {
      ...options,
      computerId,
      enabled: (options.enabled ?? true) && !suspended,
    })
  );
}

export interface ReplaceSessionInputVariables {
  queueEntryId: string;
  request: ReplaceSessionInputRequest;
}

export interface PromoteSessionInputVariables {
  queueEntryId: string;
  request: PromoteSessionInputRequest;
}

function replaceCachedInput(
  current: SessionInputsResponse | undefined,
  replacedQueueEntryId: string,
  replacement: SessionInputPayload
): SessionInputsResponse {
  if (!current) return { inputs: [replacement] };
  return withCachedInputs(
    current,
    current.inputs.map(input => (input.id === replacedQueueEntryId ? replacement : input))
  );
}

function removeCachedInput(
  current: SessionInputsResponse | undefined,
  queueEntryId: string
): SessionInputsResponse {
  return withCachedInputs(
    current,
    current?.inputs.filter(input => input.id !== queueEntryId) ?? []
  );
}

export function useReplaceSessionInput(workspaceId: string, sessionId: string) {
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const queryKey = sessionKeys.forComputer(computerId).inputQueue(workspaceId, sessionId);
  return useMutation<SessionInputPayload, Error, ReplaceSessionInputVariables>({
    mutationFn: ({ queueEntryId, request }) =>
      replaceSessionInput(workspaceId, sessionId, queueEntryId, request, undefined, computerId),
    onSuccess: (replacement, { queueEntryId }) => {
      queryClient.setQueryData<SessionInputsResponse>(queryKey, current =>
        replaceCachedInput(current, queueEntryId, replacement)
      );
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey, exact: true });
    },
  });
}

export function usePromoteSessionInput(workspaceId: string, sessionId: string) {
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const queryKey = sessionKeys.forComputer(computerId).inputQueue(workspaceId, sessionId);
  return useMutation<SessionPromptPayload, Error, PromoteSessionInputVariables>({
    mutationFn: ({ queueEntryId, request }) =>
      promoteSessionInputToSteer(
        workspaceId,
        sessionId,
        queueEntryId,
        request,
        undefined,
        computerId
      ),
    onSuccess: (_result, { queueEntryId }) => {
      queryClient.setQueryData<SessionInputsResponse>(queryKey, current =>
        removeCachedInput(current, queueEntryId)
      );
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey, exact: true });
    },
  });
}

export function useCancelSessionInput(workspaceId: string, sessionId: string) {
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const queryKey = sessionKeys.forComputer(computerId).inputQueue(workspaceId, sessionId);
  return useMutation<SessionPromptPayload, Error, string>({
    mutationFn: queueEntryId =>
      cancelQueuedSessionPrompt(workspaceId, sessionId, queueEntryId, undefined, computerId),
    onSuccess: (_result, queueEntryId) => {
      queryClient.setQueryData<SessionInputsResponse>(queryKey, current =>
        removeCachedInput(current, queueEntryId)
      );
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey, exact: true });
    },
  });
}

/** What the daemon's clear answer leaves in the list: every entry it did not cancel. */
function survivingInputs(
  current: SessionInputsResponse | undefined,
  response: SessionInputClearResponse,
  cacheChanged: boolean
): SessionInputsResponse | undefined {
  // The clear transaction lists all survivors in dispatch order, including
  // steers that started dispatching after the last queue read.
  if (!cacheChanged) {
    return withCachedInputs(
      current,
      response.inputs.filter(input => input.status !== "canceled")
    );
  }
  // A refetch may already have observed a new admission or the end of a
  // dispatch while the clear response was in flight. Preserve that list's
  // order and only reconcile the entries this clear actually touched.
  if (!current) return undefined;
  const changes = new Map(response.inputs.map(input => [input.id, input]));
  return withCachedInputs(
    current,
    current.inputs.flatMap(input => {
      const change = changes.get(input.id);
      if (!change || input.queue_generation > response.queue_generation) return [input];
      return change.status === "canceled" ? [] : [change];
    })
  );
}

export function useClearSessionInputs(workspaceId: string, sessionId: string) {
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const queryKey = sessionKeys.forComputer(computerId).inputQueue(workspaceId, sessionId);
  return useMutation<SessionInputClearResponse, Error, string[], number>({
    retry: false,
    // Structural sharing can reuse the same list even after a successful refresh.
    onMutate: () => queryClient.getQueryState(queryKey)?.dataUpdateCount ?? 0,
    mutationFn: expectedQueuedIds =>
      clearSessionInputs(workspaceId, sessionId, expectedQueuedIds, undefined, computerId),
    onSuccess: (response, _expectedQueuedIds, initialUpdates) => {
      const updates = queryClient.getQueryState(queryKey)?.dataUpdateCount ?? 0;
      queryClient.setQueryData<SessionInputsResponse>(queryKey, current =>
        survivingInputs(current, response, updates !== initialUpdates)
      );
    },
    onSettled: () => queryClient.invalidateQueries({ queryKey, exact: true }),
  });
}
