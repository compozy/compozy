import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useRef } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { isSessionUnavailable } from "../adapters/session-api-errors";
import { isGoalStarting, isLinkedGoal, requestedGoalObjective } from "../lib/linked-goal";
import { sessionKeys } from "../lib/query-keys";
import type { SessionGoalResponse, SessionState } from "../types";
import { describeGoalCommandFailure } from "../lib/session-goal-chat-transport";
import { controlSessionGoal } from "../adapters/session-goal-api";
import { useGoalCommandResult } from "./use-goal-command-result";
import { useSessionGoalFeedback } from "./use-session-store";
import { useSessionGoal } from "./use-sessions";
import { type GoalControlAction, useLoopStream } from "@/systems/loops";

interface GoalCommand {
  action: GoalControlAction;
  runId?: string;
}

export function useSessionGoalHeader(
  workspaceId: string,
  sessionId: string,
  options: {
    onPrefillComposer?: (text: string) => void;
    /**
     * One owner per session subscribes to the loop stream for reconciliation
     * (the goal strip); secondary readers pass false
     * and read the shared query cache.
     */
    stream?: boolean;
    enabled?: boolean;
    sessionState?: SessionState;
    stopping?: boolean;
    readOnly?: boolean;
    /** The main chat of an always-on agent: its Goal runs in another session. */
    alwaysOn?: boolean;
  } = {}
) {
  const locale = useLocale();

  const {
    alwaysOn = false,
    enabled = true,
    onPrefillComposer,
    stream = true,
    readOnly = false,
  } = options;
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const remote = isRemoteComputerId(computerId);
  const keys = sessionKeys.forComputer(computerId);
  const goalKey = keys.goal(workspaceId, sessionId);
  const query = useSessionGoal(workspaceId, sessionId, enabled, alwaysOn && stream);
  const feedback = useSessionGoalFeedback(sessionId, computerId);
  const applyResult = useGoalCommandResult(workspaceId, sessionId);
  const submitting = useRef(false);
  const snapshot = query.data?.goal ?? null;
  const linked = isLinkedGoal(snapshot, sessionId);
  const starting = isGoalStarting(snapshot);
  // A linked Goal has its own session, so the state of the main chat does not hold it.
  const continuationDisabledReason = linked
    ? undefined
    : options.sessionState === "stopping"
      ? m.session_actions_wait_for_the_session_to_stop_send_a({}, { locale })
      : options.stopping
        ? m.session_actions_wait_for_the_current_work_to_stop_before({}, { locale })
        : options.sessionState === "starting"
          ? m.session_actions_wait_for_the_session_to_finish_starting_before({}, { locale })
          : options.sessionState !== "active"
            ? m.session_actions_send_a_message_to_reopen_this_session_then({}, { locale })
            : undefined;

  useLoopStream(workspaceId, snapshot?.run_id ?? "", {
    enabled: enabled && snapshot?.live === true && stream && !remote,
    onEvent: frame => {
      if (frame.kind === "goal_turn_started") {
        const payload = frame.payload as Record<string, unknown> | undefined;
        const turn = typeof payload?.turn === "number" ? payload.turn : null;
        if (turn !== null) {
          queryClient.setQueryData<SessionGoalResponse>(goalKey, current =>
            current?.goal
              ? { goal: { ...current.goal, turns_used: Math.max(current.goal.turns_used, turn) } }
              : current
          );
        }
      }
      if (frame.kind === "goal_status_changed" || frame.kind === "status_changed") {
        void queryClient.invalidateQueries({ queryKey: goalKey });
      }
    },
  });

  const mutation = useMutation({
    mutationFn: async ({ action, runId }: GoalCommand) => {
      // An older read must not replace the control's acknowledged state.
      await queryClient.cancelQueries({ queryKey: goalKey });
      const operation = action === "approve" ? "resume" : action;
      const next = await controlSessionGoal(
        workspaceId,
        sessionId,
        { operation, runId },
        computerId
      );
      await queryClient.cancelQueries({ queryKey: goalKey });
      // Control errors stay beside these controls; prompt-command errors belong to the composer.
      applyResult(next, next.outcome !== "error");
      if (next.outcome === "error") {
        void queryClient.invalidateQueries({ queryKey: goalKey });
        throw new Error(
          describeGoalCommandFailure(next.reason_code, locale) ??
            m.session_actions_couldnt_update_the_goal_try_again({}, { locale })
        );
      }
      // A terminal frame can race the HTTP response; reread after installing its receipt.
      void queryClient.invalidateQueries({ queryKey: goalKey });
      return next;
    },
    onSettled: () => {
      submitting.current = false;
    },
  });

  const command = (action: GoalControlAction, shownRunId?: string) => {
    if (readOnly || submitting.current) return;
    if ((action === "resume" || action === "approve") && continuationDisabledReason) return;
    submitting.current = true;
    mutation.mutate({ action, runId: shownRunId ?? snapshot?.run_id });
  };

  const result = feedback?.result;
  const resultSnapshot = result?.snapshot;
  const replaceRequired =
    resultSnapshot &&
    (result.reason_code === "goal_replace_required" || result.reason_code === "goal_replace_stale");
  const composerAffordance = replaceRequired
    ? {
        kind: "replace" as const,
        expectedRunId: resultSnapshot.run_id,
        objective: requestedGoalObjective(feedback?.command) ?? resultSnapshot.objective,
      }
    : undefined;

  return {
    composerAffordance,
    continuationDisabledReason,
    /** Only the Goal of this session. A stop of the main chat does not stop a linked Goal. */
    hasLiveGoal: query.data === undefined ? undefined : snapshot?.live === true && !linked,
    ownSnapshot: linked ? null : snapshot,
    linked,
    // The daemon serves the Goal to the present main only. An earlier main keeps no Goal.
    error: readOnly && isSessionUnavailable(query.error) ? null : query.error,
    actionError: mutation.error,
    refreshing: query.isFetching,
    onRefresh: () => {
      void query.refetch();
    },
    onApprove:
      !readOnly && snapshot?.live && snapshot.run_status === "needs-approval"
        ? () => command("approve")
        : undefined,
    onClear: !readOnly && snapshot && !snapshot.live ? () => command("clear") : undefined,
    onStop: !readOnly && snapshot?.live ? (runId: string) => command("stop", runId) : undefined,
    onPause:
      !readOnly &&
      !starting &&
      snapshot?.live &&
      (snapshot.status === "active" || snapshot.status === "waiting")
        ? () => command("pause")
        : undefined,
    onPrefillComposer: readOnly ? undefined : onPrefillComposer,
    onResume:
      !readOnly &&
      snapshot?.live &&
      (snapshot.status === "paused" || snapshot.run_status === "paused")
        ? () => command("resume")
        : undefined,
    pendingAction: mutation.isPending ? mutation.variables.action : undefined,
    snapshot,
  };
}
