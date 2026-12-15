import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import { normalizeSessionListFilters } from "../lib/session-list-query";
import type { SessionCatalogPageResponse, SessionsQuery, SessionsResponse } from "../types";
import { SessionApiError, throwSessionRequestError } from "./session-api-errors";

function normalizeSessionsQuery(query: SessionsQuery): SessionsQuery | undefined {
  const { cursor, ...filters } = query;
  const normalizedCursor = cursor?.trim();
  const normalized: SessionsQuery = {
    ...normalizeSessionListFilters(filters),
    ...(normalizedCursor ? { cursor: normalizedCursor } : {}),
  };

  return Object.keys(normalized).length > 0 ? normalized : undefined;
}

function hasScopedLabelQuery(query: SessionsQuery | undefined): boolean {
  if (!query) return false;
  return Boolean(
    query.label_catalog_revision ||
    query.label_sort_group ||
    query.label_group_by ||
    query.label_bucket ||
    query.unlabeled ||
    query.label?.length ||
    query.exclude_label?.length ||
    query.without_label_group?.length ||
    query.label_sort_order?.length ||
    query.label_view === "threads"
  );
}

function throwUnsupportedLabelProjection(reason: string): never {
  throw new SessionApiError(reason, 503, undefined, { code: "session_labels_unsupported" });
}

function validateLabelRevision(
  expectedRevision: string | undefined,
  actualRevision: string | undefined
): void {
  if (!expectedRevision) return;
  const actual = actualRevision?.trim() ?? "";
  if (!actual) {
    throwUnsupportedLabelProjection(
      "This computer did not return the requested session label catalog revision."
    );
  }
  if (actual !== expectedRevision) {
    throw new SessionApiError(
      "Session label catalog revision changed. Reloading.",
      409,
      undefined,
      {
        code: "session_label_revision_mismatch",
      }
    );
  }
}

function validateSessionCatalogPageLabelContract(
  query: SessionsQuery | undefined,
  page: SessionCatalogPageResponse
): void {
  if (!hasScopedLabelQuery(query)) return;
  validateLabelRevision(query?.label_catalog_revision, page.label_catalog_revision);
  if ((query?.label_view === "threads" || query?.sort === "label") && page.page.unit !== "thread") {
    throwUnsupportedLabelProjection(
      "This computer did not return thread-grouped session label results."
    );
  }
  if (
    query?.label_group_by &&
    (!Array.isArray(page.label_buckets) || page.label_buckets.length === 0)
  ) {
    throwUnsupportedLabelProjection("This computer did not return session label group counts.");
  }
  const requiresSortKey = query?.sort === "label" || Boolean(query?.label_sort_group);
  for (const session of page.sessions) {
    if (!session.label_root_id?.trim()) {
      throwUnsupportedLabelProjection(
        "This computer returned a session without label root ownership."
      );
    }
    if (requiresSortKey && !session.label_sort_key?.root_id?.trim()) {
      throwUnsupportedLabelProjection(
        "This computer returned a label-sorted session without a sort key."
      );
    }
  }
}

function validateSessionFacetsLabelContract(
  query: SessionsQuery | undefined,
  facets: { label_catalog_revision?: string; label_buckets?: unknown }
): void {
  if (!hasScopedLabelQuery(query)) return;
  validateLabelRevision(query?.label_catalog_revision, facets.label_catalog_revision);
  if (
    query?.label_group_by &&
    (!Array.isArray(facets.label_buckets) || facets.label_buckets.length === 0)
  ) {
    throwUnsupportedLabelProjection("This computer did not return session label group counts.");
  }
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
  validateSessionCatalogPageLabelContract(normalized, page);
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
  validateSessionFacetsLabelContract(normalized, facets);
  return facets;
}
