import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";

import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import type { ProfileMutationScopeParams, ProfileScopeParams } from "@/systems/profiles";

import type {
  AttemptsPage,
  Case,
  CasesPage,
  EventsPage,
  StatedResult,
  StatementKind,
  WithdrawnResult,
} from "../types";

/** A read that failed. `status` 404 means absent or not accessible: the daemon answers both alike. */
export class CasesApiError extends Error {
  readonly status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = "CasesApiError";
    this.status = status;
  }
}

export const isCaseUnavailable = (error: unknown) =>
  error instanceof CasesApiError && error.status === 404;

/** One profile, or the explicit aggregate. Without it the daemon reads the default profile. */
export type CaseScope = ProfileScopeParams;

export interface CaseFilters {
  q?: string;
  state?: string[];
  source?: string[];
  agent?: string[];
  workspace_ids?: string[];
  session_id?: string;
  stage?: "worked" | "no_work" | "all";
  since?: string;
  until?: string;
  cursor?: string;
  limit?: number;
}

export type CasesQuery = CaseFilters & CaseScope;

/** One page of cases. The daemon searches, filters, orders, counts and pages before the cut. */
export async function fetchCases(query: CasesQuery, signal?: AbortSignal): Promise<CasesPage> {
  const fallback = m.cases_error_list({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/cases", {
    params: { query },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new CasesApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
  return requireResponseData(data, response, fallback);
}

/** One case. `attemptId` brings that attempt into the first page of its step. */
export async function fetchCase(
  id: string,
  scope: CaseScope,
  attemptId: string | undefined,
  signal?: AbortSignal
): Promise<Case> {
  const fallback = m.cases_error_case({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/cases/{id}", {
    params: { path: { id }, query: { ...scope, ...(attemptId ? { attempt_id: attemptId } : {}) } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new CasesApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
  return requireResponseData(data, response, fallback);
}

export interface AttemptsQuery {
  step_id: string;
  /** Brings this attempt into the first page. */
  attempt_id?: string;
  cursor?: string;
  limit?: number;
}

/** One page of the attempts of a step. */
export async function fetchCaseAttempts(
  id: string,
  scope: CaseScope,
  query: AttemptsQuery,
  signal?: AbortSignal
): Promise<AttemptsPage> {
  const fallback = m.cases_page_failed({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/cases/{id}/attempts", {
    params: { path: { id }, query: { ...query, ...scope } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new CasesApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
  return requireResponseData(data, response, fallback);
}

export interface EventsQuery {
  kind?: string[];
  from?: "start" | "end";
  cursor?: string;
  limit?: number;
}

/** One page of the events of a case, oldest first. The daemon filters and counts before the cut. */
export async function fetchCaseEvents(
  id: string,
  scope: CaseScope,
  query: EventsQuery,
  signal?: AbortSignal
): Promise<EventsPage> {
  const fallback = m.cases_events_failed({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/cases/{id}/events", {
    params: { path: { id }, query: { ...query, ...scope } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new CasesApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
  return requireResponseData(data, response, fallback);
}

export interface Statement {
  kind: StatementKind;
  note: string;
  /** One per intention: a retry sends it again, so the daemon records one statement. */
  idempotency_key: string;
}

/** Records the result that the operator states. */
export async function stateCaseOutcome(
  id: string,
  scope: ProfileMutationScopeParams,
  body: Statement
): Promise<StatedResult> {
  const fallback = m.cases_result_failed({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.POST("/api/cases/{id}/outcome", {
    params: { path: { id }, query: scope },
    body,
  });
  if (apiRequestFailed(response, error)) {
    throw new CasesApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
  return requireResponseData(data, response, fallback);
}

/** Withdraws the statement made at `statedAt`. A newer one stays and comes back in the answer. */
export async function withdrawCaseOutcome(
  id: string,
  scope: ProfileMutationScopeParams,
  statedAt?: string
): Promise<WithdrawnResult> {
  const fallback = m.cases_result_withdraw_failed({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.DELETE("/api/cases/{id}/outcome", {
    params: { path: { id }, query: { ...scope, stated_at: statedAt } },
  });
  if (apiRequestFailed(response, error)) {
    throw new CasesApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
  return requireResponseData(data, response, fallback);
}
