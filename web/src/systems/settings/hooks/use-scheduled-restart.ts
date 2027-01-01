import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import { useProfileReadScopeParams } from "@/systems/profiles";

import { answerScheduledRestart, scheduleRestart } from "../adapters/restart-schedule-api";
import { SettingsApiError } from "../adapters/settings-api-error";
import {
  isSettledSchedule,
  restartScheduleOptions,
  type RestartScheduleState,
} from "../lib/restart-schedule-query";
import { restartDialogStore } from "../stores/restart-dialog-store";
import type {
  RestartScope,
  ScheduledRestart,
  ScheduledRestartAnswer,
  ScheduleRestartRequest,
} from "../types";

const ALL_PROFILES: RestartScope = { all_profiles: true };

/** The profile in view. A linked computer has its own profiles, so its reads cover all of them. */
export function useRestartScope(computerId: ComputerId): RestartScope {
  const local = useProfileReadScopeParams();
  return isRemoteComputerId(computerId) ? ALL_PROFILES : local;
}

/** What a computer waits for before it restarts, and how the last wait ended. */
export function useScheduledRestart(computerId: ComputerId = LOCAL_COMPUTER_ID) {
  const scope = useRestartScope(computerId);
  const query = useQuery(restartScheduleOptions(computerId, scope));
  const schedule = query.data?.schedule ?? null;
  return {
    query,
    /** Undefined until the computer answered. */
    isSupported: query.data?.supported,
    schedule,
    openSchedule: schedule && !isSettledSchedule(schedule) ? schedule : null,
  };
}

/** Writes an answer of the daemon over a poll that started before it. */
function usePublishSchedule(computerId: ComputerId) {
  const queryClient = useQueryClient();
  const { queryKey } = restartScheduleOptions(computerId, useRestartScope(computerId));
  return async (schedule: ScheduledRestart) => {
    await queryClient.cancelQueries({ queryKey });
    queryClient.setQueryData<RestartScheduleState>(queryKey, { supported: true, schedule });
  };
}

/** Waits until CompozyOS is idle, then restarts or updates it. */
export function useScheduleRestart(computerId: ComputerId = LOCAL_COMPUTER_ID) {
  const queryClient = useQueryClient();
  const scope = useRestartScope(computerId);
  const options = restartScheduleOptions(computerId, scope);
  const publish = usePublishSchedule(computerId);
  return useMutation({
    mutationFn: async (request: ScheduleRestartRequest) => {
      try {
        return await scheduleRestart(computerId, request, scope);
      } catch (error) {
        if (!hasCode(error, "restart_already_scheduled")) throw error;
        const current = await queryClient.fetchQuery({ ...options, staleTime: 0 });
        // Another device already asked for the same thing.
        if (current.schedule?.action === request.action) return current.schedule;
        throw error;
      }
    },
    onSuccess: schedule => (schedule ? publish(schedule) : undefined),
    // A refusal can mean that the schedule changed on another device.
    onError: () => queryClient.invalidateQueries({ queryKey: options.queryKey }),
  });
}

interface AnswerInput {
  schedule: ScheduledRestart;
  answer: ScheduledRestartAnswer;
}

/**
 * Answers a schedule. When another device answered first, or the schedule moved on, the answer
 * changes nothing and the page shows the new state.
 */
export function useAnswerScheduledRestart(computerId: ComputerId = LOCAL_COMPUTER_ID) {
  const queryClient = useQueryClient();
  const scope = useRestartScope(computerId);
  const { queryKey } = restartScheduleOptions(computerId, scope);
  const publish = usePublishSchedule(computerId);
  return useMutation({
    mutationFn: async ({ schedule, answer }: AnswerInput) => {
      try {
        return await answerScheduledRestart(computerId, schedule, answer, scope);
      } catch (error) {
        if (hasCode(error, "schedule_changed") || hasCode(error, "no_scheduled_restart")) {
          return null;
        }
        throw error;
      }
    },
    onSuccess: async (schedule, { answer }) => {
      if (!schedule) {
        await queryClient.invalidateQueries({ queryKey });
        return;
      }
      if (answer === "cancel") {
        restartDialogStore.trigger.endedScheduleDismissed({ scheduleId: schedule.id });
      }
      await publish(schedule);
    },
    onError: error => notifyUser({ message: error.message, tone: "error" }),
  });
}

function hasCode(error: unknown, code: string): boolean {
  return error instanceof SettingsApiError && error.code === code;
}
