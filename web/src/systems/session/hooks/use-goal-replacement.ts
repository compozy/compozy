import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { createClientId } from "@/lib/client-id";

import { mutateSessionGoal } from "../adapters/session-goal-api";
import { goalReplacement, type GoalReplacement } from "../lib/linked-goal";
import { sessionKeys } from "../lib/query-keys";
import { describeGoalCommandFailure } from "../lib/session-goal-chat-transport";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import { sessionStore } from "../stores/session-store";
import { useGoalCommandResult } from "./use-goal-command-result";
import { useSessionGoalFeedback } from "./use-session-store";
import { useSessionGoal } from "./use-sessions";

/** The open Goal that stands in the way of the last `/goal` command of a main chat. */
export function useGoalReplacementQuestion(workspaceId: string, sessionId: string) {
  const feedback = useSessionGoalFeedback(sessionId);
  const { data } = useSessionGoal(workspaceId, sessionId, feedback?.errorVisible === true);
  return goalReplacement(feedback, data?.goal ?? null, sessionId);
}

/** Answers one question. A repeated answer keeps its request ID, so it starts one Goal only. */
export function useGoalReplacement(
  workspaceId: string,
  sessionId: string,
  { open, objective }: GoalReplacement
) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const applyResult = useGoalCommandResult(workspaceId, sessionId);
  const goalKey = sessionKeys.forComputer(computerId).goal(workspaceId, sessionId);
  const [requestId] = useState(createClientId);
  const replacement = useMutation({
    mutationFn: async () => {
      await queryClient.cancelQueries({ queryKey: goalKey });
      const next = await mutateSessionGoal(
        workspaceId,
        sessionId,
        {
          operation: "replace",
          objective,
          expected_run_id: open.run_id,
          request_id: requestId,
        },
        undefined,
        computerId
      );
      if (next.outcome === "error" && next.snapshot === null) {
        throw new Error(
          describeGoalCommandFailure(next.reason_code, locale) ??
            m.session_actions_couldnt_update_the_goal_try_again({}, { locale })
        );
      }
      // A newer open Goal comes back with its snapshot, and the question names it.
      applyResult(next, true);
      void queryClient.invalidateQueries({ queryKey: goalKey });
    },
  });
  return {
    error: replacement.error,
    pending: replacement.isPending,
    onReplace: () => {
      if (!replacement.isPending) replacement.mutate();
    },
    onKeep: () =>
      sessionStore.trigger.goalErrorAcknowledged({
        sessionId: sessionRowKeyFor({ id: sessionId, computerId }),
      }),
  };
}
