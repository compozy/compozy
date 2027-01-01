import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import {
  apiClient,
  apiClientFor,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";
import type { ProfileScopeParams } from "@/systems/profiles";

import type {
  AutomationDiscardedEvent,
  AutomationPrecheckTest,
  AutomationRun,
  AutomationTriggerTemplate,
} from "../types";
import { AutomationApiError } from "./automation-api-error";

function checksApiError(message: string, response: Response, error: unknown): AutomationApiError {
  return new AutomationApiError(
    defaultApiErrorMessage(message, response, error),
    response.status,
    apiErrorCode(error)
  );
}

/** Reads the source of the saved check. It starts no run and keeps the position of the check. */
export async function testAutomationPrecheck(
  id: string,
  profile: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AutomationPrecheckTest> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/automation/jobs/{id}/precheck/test",
    { params: { path: { id }, query: { profile } }, signal }
  );
  const fallback = m.automation_check_test_failed({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw checksApiError(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

/** The last events that the rules of one job or trigger stopped, newest first. */
export async function listAutomationDiscardedEvents(
  kind: "job" | "trigger",
  id: string,
  scope: ProfileScopeParams,
  signal?: AbortSignal
): Promise<AutomationDiscardedEvent[]> {
  const params = { path: { id }, query: scope };
  const { data, error, response } =
    kind === "job"
      ? await apiClient.GET("/api/automation/jobs/{id}/discarded", { params, signal })
      : await apiClient.GET("/api/automation/triggers/{id}/discarded", { params, signal });
  const fallback = m.automation_discarded_failed_to_load({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw checksApiError(fallback, response, error);
  return requireResponseData(data, response, fallback).events;
}

/** Starts the automation with a discarded event. A second call gives the same run. */
export async function replayAutomationDiscardedEvent(
  eventId: string,
  profile: string,
  signal?: AbortSignal
): Promise<AutomationRun> {
  const { data, error, response } = await apiClient.POST(
    "/api/automation/discarded/{event_id}/run",
    { params: { path: { event_id: eventId }, query: { profile } }, signal }
  );
  const fallback = m.automation_discarded_failed_to_run({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw checksApiError(fallback, response, error);
  return requireResponseData(data, response, fallback).run;
}

/** One run by its ID. */
export async function getAutomationRun(
  id: string,
  scope: ProfileScopeParams,
  signal?: AbortSignal
): Promise<AutomationRun> {
  const { data, error, response } = await apiClient.GET("/api/automation/runs/{id}", {
    params: { path: { id }, query: scope },
    signal,
  });
  const fallback = m.automation_failed_to_load_automation_runs({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw checksApiError(fallback, response, error);
  return requireResponseData(data, response, fallback).run;
}

/** The ready triggers of this computer, with their fields, operators and a sample. */
export async function listAutomationTriggerTemplates(
  scope: ProfileScopeParams,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AutomationTriggerTemplate[]> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/automation/trigger-templates",
    { params: { query: scope }, signal }
  );
  const fallback = m.automation_templates_failed_to_load({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw checksApiError(fallback, response, error);
  return requireResponseData(data, response, fallback).templates;
}
