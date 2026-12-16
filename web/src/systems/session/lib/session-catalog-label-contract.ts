import type { SessionCatalogPageResponse, SessionPayload, SessionsQuery } from "../types";

export interface LabelProjectionFailure {
  status: 409 | 503;
  code: "session_label_revision_mismatch" | "session_labels_unsupported";
  message: string;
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
    query.label_view === "threads" ||
    query.sort === "label"
  );
}

function unsupportedLabelProjection(message: string): LabelProjectionFailure {
  return { status: 503, code: "session_labels_unsupported", message };
}

function validateLabelRevision(
  expectedRevision: string | undefined,
  actualRevision: string | undefined
): LabelProjectionFailure | null {
  if (!expectedRevision) return null;
  const actual = actualRevision?.trim() ?? "";
  if (!actual) {
    return unsupportedLabelProjection(
      "This computer did not return the requested session label catalog revision."
    );
  }
  if (actual !== expectedRevision) {
    return {
      status: 409,
      code: "session_label_revision_mismatch",
      message: "Session label catalog revision changed. Reloading.",
    };
  }
  return null;
}

function isValidLabelSortKey(
  sortKey: SessionPayload["label_sort_key"],
  expectedRootId: string
): boolean {
  if (!sortKey || typeof sortKey !== "object") return false;
  if (typeof sortKey.root_id !== "string" || sortKey.root_id.trim() !== expectedRootId) {
    return false;
  }
  if (typeof sortKey.created_at !== "string" || sortKey.created_at.trim().length === 0) {
    return false;
  }
  if (
    sortKey.value_id !== null &&
    (typeof sortKey.value_id !== "string" || sortKey.value_id.trim().length === 0)
  ) {
    return false;
  }
  if (typeof sortKey.archived !== "boolean") return false;
  if (
    sortKey.position !== null &&
    (typeof sortKey.position !== "number" || !Number.isFinite(sortKey.position))
  ) {
    return false;
  }
  return true;
}

/**
 * Validates that a `/api/sessions` response fulfills the requested label wire contract.
 * Shared across live wire decoding and cached Together/Board page checks so older or degraded
 * peers never silently pass unprojected rows.
 */
export function validateSessionCatalogPageLabelContract(
  query: SessionsQuery | undefined,
  page: SessionCatalogPageResponse
): LabelProjectionFailure | null {
  if (!hasScopedLabelQuery(query)) return null;
  const revisionFailure = validateLabelRevision(
    query?.label_catalog_revision,
    page.label_catalog_revision
  );
  if (revisionFailure) return revisionFailure;

  const expectsThreadUnit =
    query?.label_view === "threads" || (query?.sort === "label" && query?.label_view !== "rows");
  if (expectsThreadUnit && page.page.unit !== "thread") {
    return unsupportedLabelProjection(
      "This computer did not return thread-grouped session label results."
    );
  }
  if (
    query?.label_group_by &&
    (!Array.isArray(page.label_buckets) || page.label_buckets.length === 0)
  ) {
    return unsupportedLabelProjection("This computer did not return session label group counts.");
  }

  const requiresSortKey = query?.sort === "label" || Boolean(query?.label_sort_group);
  const requiresContextualOwner = Boolean(
    query?.include_ancestors || expectsThreadUnit || query?.sort === "label"
  );
  const ownersById = new Map<string, SessionPayload>();

  for (const session of page.sessions) {
    const rootId = session.label_root_id?.trim() ?? "";
    if (!rootId) {
      return unsupportedLabelProjection(
        "This computer returned a session without label root ownership."
      );
    }
    if (requiresSortKey && !isValidLabelSortKey(session.label_sort_key, rootId)) {
      return unsupportedLabelProjection(
        "This computer returned a label-sorted session without a valid sort key."
      );
    }
    ownersById.set(session.id, session);
  }

  for (const ancestor of page.ancestors ?? []) {
    const rootId = ancestor.label_root_id?.trim() ?? "";
    if (!rootId) {
      return unsupportedLabelProjection(
        "This computer returned an ancestor without label root ownership."
      );
    }
    ownersById.set(ancestor.id, ancestor);
  }

  if (requiresContextualOwner) {
    for (const session of page.sessions) {
      const rootId = session.label_root_id!.trim();
      if (rootId === session.id) continue;
      const owner = ownersById.get(rootId);
      if (!owner || owner.label_root_id?.trim() !== owner.id) {
        return unsupportedLabelProjection(
          "This computer returned a child session without its contextual root owner."
        );
      }
      if (requiresSortKey && !isValidLabelSortKey(owner.label_sort_key, owner.id)) {
        return unsupportedLabelProjection(
          "This computer returned a contextual root session without a valid sort key."
        );
      }
    }
  }

  return null;
}

export function isValidSessionCatalogPageLabelContract(
  query: SessionsQuery | undefined,
  page: SessionCatalogPageResponse
): boolean {
  return validateSessionCatalogPageLabelContract(query, page) === null;
}

export function validateSessionFacetsLabelContract(
  query: SessionsQuery | undefined,
  facets: { label_catalog_revision?: string; label_buckets?: unknown }
): LabelProjectionFailure | null {
  if (!hasScopedLabelQuery(query)) return null;
  const revisionFailure = validateLabelRevision(
    query?.label_catalog_revision,
    facets.label_catalog_revision
  );
  if (revisionFailure) return revisionFailure;
  if (
    query?.label_group_by &&
    (!Array.isArray(facets.label_buckets) || facets.label_buckets.length === 0)
  ) {
    return unsupportedLabelProjection("This computer did not return session label group counts.");
  }
  return null;
}
