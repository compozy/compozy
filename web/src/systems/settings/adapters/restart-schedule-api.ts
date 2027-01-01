import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/restart";

import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type {
  RestartImpact,
  RestartScope,
  ScheduledRestart,
  ScheduledRestartAnswer,
  ScheduleRestartRequest,
} from "../types";
import { settingsApiErrorFromResponse } from "./settings-api-error";

function unwrap<T>(result: { data?: T; error?: unknown; response: Response }, message: string): T {
  if (apiRequestFailed(result.response, result.error)) {
    throw settingsApiErrorFromResponse(message, result.response, result.error);
  }
  return requireResponseData(result.data, result.response, message);
}

export async function getRestartImpact(
  computerId: ComputerId,
  scope: RestartScope,
  signal?: AbortSignal
): Promise<RestartImpact> {
  return unwrap(
    await apiClientFor(computerId).GET("/api/daemon/restart-impact", {
      params: { query: scope },
      signal,
    }),
    m.restart_check_failed({}, { locale: getLocale() })
  );
}

/** The schedule that still waits, asks or applies. */
export async function getOpenScheduledRestart(
  computerId: ComputerId,
  scope: RestartScope,
  signal?: AbortSignal
): Promise<ScheduledRestart | null> {
  const body = unwrap(
    await apiClientFor(computerId).GET("/api/daemon/scheduled-restarts", {
      params: { query: scope },
      signal,
    }),
    m.restart_load_schedule_failed({}, { locale: getLocale() })
  );
  return body.scheduled_restart ?? null;
}

/** One schedule by ID, also after it ended. */
export async function getScheduledRestart(
  computerId: ComputerId,
  id: string,
  scope: RestartScope,
  signal?: AbortSignal
): Promise<ScheduledRestart | null> {
  const body = unwrap(
    await apiClientFor(computerId).GET("/api/daemon/scheduled-restarts/{id}", {
      params: { path: { id }, query: scope },
      signal,
    }),
    m.restart_load_schedule_failed({}, { locale: getLocale() })
  );
  return body.scheduled_restart ?? null;
}

export async function scheduleRestart(
  computerId: ComputerId,
  request: ScheduleRestartRequest,
  scope: RestartScope
): Promise<ScheduledRestart | null> {
  const body = unwrap(
    await apiClientFor(computerId).POST("/api/daemon/scheduled-restarts", {
      params: { query: scope },
      body: request,
    }),
    m.restart_schedule_failed({}, { locale: getLocale() })
  );
  return body.scheduled_restart ?? null;
}

/** `revision` says which state the person answered, so a late answer changes nothing. */
export async function answerScheduledRestart(
  computerId: ComputerId,
  schedule: Pick<ScheduledRestart, "id" | "revision">,
  answer: ScheduledRestartAnswer,
  scope: RestartScope
): Promise<ScheduledRestart | null> {
  const body = unwrap(
    await apiClientFor(computerId).POST("/api/daemon/scheduled-restarts/{id}/answer", {
      params: { path: { id: schedule.id }, query: scope },
      body: { answer, revision: schedule.revision },
    }),
    m.restart_answer_failed({}, { locale: getLocale() })
  );
  return body.scheduled_restart ?? null;
}
