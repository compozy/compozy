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
    params: { query: normalized },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, "Failed to fetch sessions");
  }
  const page = requireResponseData(data, response, "Failed to fetch sessions");
  throwLabelProjectionFailure(validateSessionCatalogPageLabelContract(normalized, page));
  return page;
}

/** Exact counted catalog for consumers that present population totals. */
export async function fetchSessions(
  query: SessionsQuery = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionsResponse> {
  const response = await fetchSessionCatalogPage(query, signal, computerId);
  if (response.page.total == null) throw new Error("Session catalog count was not returned");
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
    throwSessionRequestError(response, error, "Failed to fetch session counts");
  const facets = requireResponseData(data, response, "Failed to fetch session counts");
  throwLabelProjectionFailure(validateSessionFacetsLabelContract(normalized, facets));
  return facets;
}
