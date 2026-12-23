import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";

import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type { Case, CasesPage } from "../types";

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

export interface CasesQuery {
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
  attemptId: string | undefined,
  signal?: AbortSignal
): Promise<Case> {
  const fallback = m.cases_error_case({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/cases/{id}", {
    params: { path: { id }, query: attemptId ? { attempt_id: attemptId } : {} },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new CasesApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
  return requireResponseData(data, response, fallback);
}
