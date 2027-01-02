import { queryOptions } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import {
  getOpenScheduledRestart,
  getRestartImpact,
  getScheduledRestart,
} from "../adapters/restart-schedule-api";
import { SettingsApiError } from "../adapters/settings-api-error";
import type { RestartScope, ScheduledRestart, ScheduleRestartRequest } from "../types";
import { settingsKeys } from "./query-keys";
import { getErrorStatus, shouldRetrySettingsQuery } from "./query-options";

/** The dialog shows the list as it changes. */
const IMPACT_POLL_INTERVAL = 3_000;
/** While a restart waits, asks or runs. */
const OPEN_SCHEDULE_POLL_INTERVAL = 3_000;
/** Another device or an agent can schedule a restart. */
const RESTING_SCHEDULE_POLL_INTERVAL = 15_000;

export interface RestartScheduleState {
  /** False for a CompozyOS version that cannot wait until it is idle. */
  supported: boolean;
  /** The open schedule, or the one that this page saw end. */
  schedule: ScheduledRestart | null;
}

const UNSUPPORTED: RestartScheduleState = { supported: false, schedule: null };

const SETTLED_STATES: readonly ScheduledRestart["state"][] = [
  "applied",
  "failed",
  "canceled",
  "superseded",
];

export function isSettledSchedule(schedule: ScheduledRestart): boolean {
  return SETTLED_STATES.includes(schedule.state);
}

/**
 * True when the schedule does all that the request asks for. An update can wait for the desktop app
 * alone, and an update request without targets does not say yet what it installs.
 */
export function scheduleCoversRequest(
  schedule: ScheduledRestart,
  request: ScheduleRestartRequest
): boolean {
  if (schedule.action !== request.action) return false;
  if (request.action === "restart") return true;
  const requested: readonly string[] = request.targets ?? [];
  const scheduled = new Set<string>(schedule.targets);
  return requested.length > 0 && requested.every(target => scheduled.has(target));
}

/**
 * An older CompozyOS has no schedule route. The bridge refuses a linked computer with an
 * incompatible version before the request arrives, which means the same to the person.
 */
function isScheduleUnsupported(error: unknown): boolean {
  return (
    error instanceof SettingsApiError &&
    (error.status === 404 || error.code === "computer_incompatible")
  );
}

/**
 * Reads the open schedule. When the schedule that this page followed is no longer open, reads how
 * it ended, so a failure or a cancel on another device reaches the person.
 */
async function readRestartSchedule(
  computerId: ComputerId,
  scope: RestartScope,
  previous: ScheduledRestart | null,
  signal: AbortSignal
): Promise<RestartScheduleState> {
  let open: ScheduledRestart | null;
  try {
    open = await getOpenScheduledRestart(computerId, scope, signal);
  } catch (error) {
    if (isScheduleUnsupported(error)) return UNSUPPORTED;
    throw error;
  }
  if (open || !previous) return { supported: true, schedule: open };
  if (isSettledSchedule(previous)) return { supported: true, schedule: previous };
  const settled = await getScheduledRestart(computerId, previous.id, scope, signal).catch(error => {
    if (getErrorStatus(error) === 404) return null;
    throw error;
  });
  return { supported: true, schedule: settled };
}

export function restartScheduleOptions(computerId: ComputerId, scope: RestartScope) {
  const queryKey = settingsKeys.forComputer(computerId).restartSchedule(scope);
  return queryOptions({
    queryKey,
    queryFn: ({ client, signal }) =>
      readRestartSchedule(
        normalizeComputerId(computerId),
        scope,
        client.getQueryData<RestartScheduleState>(queryKey)?.schedule ?? null,
        signal
      ),
    staleTime: OPEN_SCHEDULE_POLL_INTERVAL,
    refetchInterval: query => {
      const state = query.state.data;
      if (state?.supported === false || getErrorStatus(query.state.error) === 403) return false;
      return state?.schedule && !isSettledSchedule(state.schedule)
        ? OPEN_SCHEDULE_POLL_INTERVAL
        : RESTING_SCHEDULE_POLL_INTERVAL;
    },
    retry: shouldRetrySettingsQuery,
  });
}

export function restartImpactOptions(computerId: ComputerId, scope: RestartScope, enabled = true) {
  return queryOptions({
    queryKey: settingsKeys.forComputer(computerId).restartImpact(scope),
    queryFn: ({ signal }) => getRestartImpact(normalizeComputerId(computerId), scope, signal),
    enabled,
    // The dialog marks what is new since it opened, so it never starts from an earlier list.
    gcTime: 0,
    staleTime: 0,
    refetchInterval: IMPACT_POLL_INTERVAL,
    retry: shouldRetrySettingsQuery,
  });
}
