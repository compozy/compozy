import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";

import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import { CasesApiError } from "./cases-api";

/** One profile's rows, or the owner-labeled aggregate of all of them. */
export type QuietScope = { profile?: string; all_profiles?: boolean };

export type QuietReadQuery = QuietScope & {
  instance?: string;
  since?: string;
  reason?: string;
};

/** The fields of a group or of a failed source, copied into the check-ins read. */
export type QuietRowsQuery = QuietScope & {
  quiet_reason?: string;
  raw_reason?: string;
  evidence?: string;
  failed_source?: string;
  since?: string;
  until?: string;
  cursor?: string;
  limit?: number;
};

/** Groups, failed sources and totals. The daemon classifies and counts. */
export async function fetchQuietCheckIns(query: QuietReadQuery, signal?: AbortSignal) {
  const fallback = m.cases_quiet_error({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/agent-instances/quiet-check-ins", {
    params: { query },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new CasesApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
  return requireResponseData(data, response, fallback);
}

/** One page of the heartbeats behind a group or a failed source, newest first. */
export async function fetchQuietRows(id: string, query: QuietRowsQuery, signal?: AbortSignal) {
  const fallback = m.cases_quiet_error({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/agent-instances/{id}/check-ins", {
    params: { path: { id }, query },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new CasesApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
  return requireResponseData(data, response, fallback);
}
