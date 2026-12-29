import type { OperationQuery } from "@/lib/api-contract";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import {
  expectedActiveGroupLabelIds,
  isValidLabelBucketsContract,
  isValidSessionCatalogPageLabelContract,
  isValidSourceGroupedBuckets,
  validateLabelBucketsContract,
  validateSessionCatalogPageLabelContract,
  validateSessionFacetsLabelContract,
  validateSourceGroupedBuckets,
  type LabelBucketsValidationOptions,
  type LabelProjectionFailure,
} from "../lib/session-catalog-label-contract";
import { normalizeSessionListFilters } from "../lib/session-list-query";
import type { SessionCatalogPageResponse, SessionsQuery, SessionsResponse } from "../types";
import { SessionApiError, throwSessionRequestError } from "./session-api-errors";

export {
  expectedActiveGroupLabelIds,
  isValidLabelBucketsContract,
  isValidSessionCatalogPageLabelContract,
  isValidSourceGroupedBuckets,
  validateLabelBucketsContract,
  validateSessionCatalogPageLabelContract,
  validateSessionFacetsLabelContract,
  validateSourceGroupedBuckets,
  type LabelBucketsValidationOptions,
  type LabelProjectionFailure,
};

function normalizeSessionsQuery(query: SessionsQuery): SessionsQuery | undefined {
  const { cursor, ...filters } = query;
  const normalizedCursor = cursor?.trim();
  const normalized: SessionsQuery = {
    ...normalizeSessionListFilters(filters),
    ...(normalizedCursor ? { cursor: normalizedCursor } : {}),
  };

  return Object.keys(normalized).length > 0 ? normalized : undefined;
}

function throwLabelProjectionFailure(failure: LabelProjectionFailure | null): void {
  if (!failure) return;
  throw new SessionApiError(failure.message, failure.status, undefined, { code: failure.code });
}

export async function fetchSessionCatalogPage(
  query: SessionsQuery = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionCatalogPageResponse> {
  const normalized = normalizeSessionsQuery(query);
  const { data, error, response } = await apiClientFor(computerId).GET("/api/sessions", {
    // The commands and the capabilities of a session come from the read of that session.
    params: { query: { ...normalized, include_capabilities: false } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_sessions({}, { locale: getLocale() })
    );
  }
  const page = requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_sessions({}, { locale: getLocale() })
  );
  throwLabelProjectionFailure(
    validateSessionCatalogPageLabelContract(normalized, page, undefined, getLocale())
  );
  return page;
}

/** Exact counted catalog for consumers that present population totals. */
export async function fetchSessions(
  query: SessionsQuery = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionsResponse> {
  const response = await fetchSessionCatalogPage(query, signal, computerId);
  if (response.page.total == null)
    throw new Error(
      m.session_api_session_catalog_count_was_not_returned({}, { locale: getLocale() })
    );
  return { ...response, page: { ...response.page, total: response.page.total } };
}

export async function fetchSessionFacets(
  query: SessionsQuery = {},
  signal?: AbortSignal,
  computerId?: ComputerId
) {
  const normalized = normalizeSessionsQuery(query);
  const { data, error, response } = await apiClientFor(computerId).GET("/api/sessions/facets", {
    params: { query: normalized },
    signal,
  });
  if (apiRequestFailed(response, error))
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_session_counts({}, { locale: getLocale() })
    );
  const facets = requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_session_counts({}, { locale: getLocale() })
  );
  throwLabelProjectionFailure(
    validateSessionFacetsLabelContract(normalized, facets, undefined, getLocale())
  );
  return facets;
}

export async function fetchSessionRows(
  query: OperationQuery<"listSessionRows">,
  signal: AbortSignal
) {
  const { data, error, response } = await apiClientFor().GET("/api/sessions/rows", {
    params: { query },
    signal,
  });
  const message = m.session_api_failed_to_fetch_sessions({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throwSessionRequestError(response, error, message);
  return requireResponseData(data, response, message);
}
