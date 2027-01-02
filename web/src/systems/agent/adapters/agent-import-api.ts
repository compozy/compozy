import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";

import {
  apiClient,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  AgentImportPlan,
  AgentImportResult,
  AgentImportSources,
  ApplyAgentImportParams,
  PlanAgentImportParams,
} from "../types";
import { AgentApiError } from "./agent-api";

/** A refused import. `plan` is the new preview when the source changed after the last one. */
export class AgentImportError extends AgentApiError {
  constructor(
    message: string,
    status: number,
    readonly code: string | undefined,
    readonly plan: AgentImportPlan | null = null
  ) {
    super(message, status);
    this.name = "AgentImportError";
  }
}

function importFailure(
  fallback: string,
  response: Response,
  error: unknown,
  plan?: AgentImportPlan | null
) {
  return new AgentImportError(
    defaultApiErrorMessage(fallback, response, error),
    response.status,
    apiErrorCode(error),
    plan
  );
}

/** The agents of other apps on the computer of the daemon. This read writes nothing. */
export async function fetchAgentImportSources(
  profile: string,
  signal?: AbortSignal
): Promise<AgentImportSources> {
  const fallback = m.agent_import_sources_failed({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/agent-imports/sources", {
    params: { query: { profile } },
    signal,
  });
  if (apiRequestFailed(response, error)) throw importFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

/** Reads one agent and says what would enter. It writes nothing. */
export async function planAgentImport(
  profile: string,
  params: PlanAgentImportParams
): Promise<AgentImportPlan> {
  const fallback = m.agent_import_plan_failed({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.POST("/api/agent-imports/plans", {
    params: { query: { profile } },
    body: params,
  });
  if (apiRequestFailed(response, error)) throw importFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function applyAgentImport(
  profile: string,
  id: string,
  params: ApplyAgentImportParams
): Promise<AgentImportResult> {
  const fallback = m.agent_import_apply_failed({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.POST("/api/agent-imports/plans/{id}/apply", {
    params: { path: { id }, query: { profile } },
    body: params,
  });
  if (apiRequestFailed(response, error)) {
    throw importFailure(
      fallback,
      response,
      error,
      error && "plan" in error ? error.plan : undefined
    );
  }
  return requireResponseData(data, response, fallback);
}
