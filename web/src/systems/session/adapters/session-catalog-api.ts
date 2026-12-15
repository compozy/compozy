import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type { OperationQuery, OperationResponse } from "@/lib/api-contract";
import { normalizeSessionListFilters } from "../lib/session-list-query";
import type { SessionLabelBucket } from "../lib/session-labels-types";
import type { SessionCatalogPageResponse, SessionsQuery, SessionsResponse } from "../types";
import { throwSessionRequestError } from "./session-api-errors";

export type SessionFacetsResponse = OperationResponse<"getSessionFacets", 200> & {
  label_catalog_revision?: string;
  label_buckets?: SessionLabelBucket[];
};

function toWireSessionsQuery(query: SessionsQuery): OperationQuery<"listSessions"> | undefined {
  return normalizeSessionsQuery(query) as OperationQuery<"listSessions"> | undefined;
}

function normalizeSessionsQuery(query: SessionsQuery): SessionsQuery | undefined {
  const { cursor, ...filters } = query;
  const normalizedCursor = cursor?.trim();
  const normalized: SessionsQuery = {
    ...normalizeSessionListFilters(filters),
    ...(normalizedCursor ? { cursor: normalizedCursor } : {}),
  };

  return Object.keys(normalized).length > 0 ? normalized : undefined;
}

export async function fetchSessionCatalogPage(
  query: SessionsQuery = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionCatalogPageResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET("/api/sessions", {
    params: { query: toWireSessionsQuery(query) },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, "Failed to fetch sessions");
  }
  return requireResponseData(
    data,
    response,
    "Failed to fetch sessions"
  ) as SessionCatalogPageResponse;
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
): Promise<SessionFacetsResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET("/api/sessions/facets", {
    params: { query: toWireSessionsQuery(query) },
    signal,
  });
  if (apiRequestFailed(response, error))
    throwSessionRequestError(response, error, "Failed to fetch session counts");
  return requireResponseData(
    data,
    response,
    "Failed to fetch session counts"
  ) as SessionFacetsResponse;
}
