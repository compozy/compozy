import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";

import {
  apiClient,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import type { OperationResponse } from "@/lib/api-contract";

import type {
  FirstTaskCatalog,
  FirstTaskRun,
  FirstTaskScope,
  StartFirstTaskRequest,
} from "../types";
import { DashboardApiError } from "./dashboard-api-errors";

export type FirstTaskRoutineSuggestion = OperationResponse<
  "suggestFirstTaskRoutine",
  200
>["suggestion"];

/** A refusal of the first task routes, with its stable code and the run that it names. */
export class FirstTaskApiError extends DashboardApiError {
  readonly code: string | undefined;
  /** The run in progress, when it belongs to the same project. */
  readonly runId: string | undefined;

  constructor(message: string, status: number, code?: string, runId?: string) {
    super(message, status);
    this.name = "FirstTaskApiError";
    this.code = code;
    this.runId = runId;
  }
}

function runningTaskId(error: unknown): string | undefined {
  if (error === null || typeof error !== "object") return undefined;
  const details: unknown = Reflect.get(error, "details");
  if (details === null || typeof details !== "object") return undefined;
  const runId: unknown = Reflect.get(details, "run_id");
  return typeof runId === "string" && runId !== "" ? runId : undefined;
}

function firstTaskError(fallback: string, response: Response, error: unknown): FirstTaskApiError {
  return new FirstTaskApiError(
    defaultApiErrorMessage(fallback, response, error),
    response.status,
    apiErrorCode(error),
    runningTaskId(error)
  );
}

export async function listFirstTasks(
  scope: FirstTaskScope,
  { locale, provider }: { locale: string; provider: string | null },
  signal?: AbortSignal
): Promise<FirstTaskCatalog> {
  const fallback = m.dashboard_first_failed_to_load_tasks({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/first-tasks", {
    params: { query: { ...scope, locale, ...(provider ? { provider } : {}) } },
    signal,
  });
  if (apiRequestFailed(response, error)) throw firstTaskError(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function startFirstTask(
  profile: string,
  body: StartFirstTaskRequest
): Promise<FirstTaskRun> {
  const fallback = m.dashboard_first_failed_to_start({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.POST("/api/first-tasks/runs", {
    params: { query: { profile } },
    body,
  });
  if (apiRequestFailed(response, error)) throw firstTaskError(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function getFirstTaskRun(
  scope: FirstTaskScope,
  id: string,
  signal?: AbortSignal
): Promise<FirstTaskRun> {
  const fallback = m.dashboard_first_failed_to_load_run({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/first-tasks/runs/{id}", {
    params: { path: { id }, query: scope },
    signal,
  });
  if (apiRequestFailed(response, error)) throw firstTaskError(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function cancelFirstTaskRun(scope: FirstTaskScope, id: string): Promise<FirstTaskRun> {
  const fallback = m.dashboard_first_failed_to_cancel({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.POST("/api/first-tasks/runs/{id}/cancel", {
    params: { path: { id }, query: scope },
  });
  if (apiRequestFailed(response, error)) throw firstTaskError(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

/** The routine that the daemon suggests for a finished task. It schedules nothing. */
export async function suggestFirstTaskRoutine(
  scope: FirstTaskScope,
  id: string,
  locale: string
): Promise<FirstTaskRoutineSuggestion> {
  const fallback = m.dashboard_first_failed_to_suggest_routine({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.POST("/api/first-tasks/runs/{id}/routine", {
    params: { path: { id }, query: { ...scope, locale } },
  });
  if (apiRequestFailed(response, error)) throw firstTaskError(fallback, response, error);
  return requireResponseData(data, response, fallback).suggestion;
}
