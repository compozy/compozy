import type { SessionLabelSourceCatalog } from "./session-labels-types";
import type { SessionCatalogPageResponse, SessionPayload, SessionsQuery } from "../types";

export interface LabelProjectionFailure {
  status: 409 | 503;
  code: "session_label_revision_mismatch" | "session_labels_unsupported";
  message: string;
}

export interface LabelBucketsValidationOptions {
  /** Known active label IDs for the compiled `label_group_by` on this source (never sent on wire). */
  expectedActiveLabelIds?: Iterable<string>;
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

/** Collects every active label ID belonging to `groupId` in a source's known label catalog. */
export function expectedActiveGroupLabelIds(
  source: Pick<SessionLabelSourceCatalog, "labels">,
  groupId: string
): string[] {
  const trimmedGroupId = groupId.trim();
  if (!trimmedGroupId) return [];
  const ids: string[] = [];
  for (const label of source.labels) {
    if (!label.archived && label.group_id === trimmedGroupId) {
      ids.push(label.id);
    }
  }
  return ids;
}

function isValidArchivedBucketLabel(archivedLabel: unknown, expectedLabelId: string): boolean {
  if (!archivedLabel || typeof archivedLabel !== "object") return false;
  const id = Reflect.get(archivedLabel, "id");
  const name = Reflect.get(archivedLabel, "name");
  const archived = Reflect.get(archivedLabel, "archived");
  return (
    typeof id === "string" &&
    id === expectedLabelId &&
    typeof name === "string" &&
    name.trim().length > 0 &&
    archived === true
  );
}

/**
 * Validates `label_buckets` against the daemon contract (`internal/store/globaldb/session_label_filter.go`):
 * - Non-empty array of valid `{ label_id, total, archived_label? }` entries.
 * - Distinct `label_id`s (at most one `null` entry).
 * - Safe non-negative integer totals.
 * - Explicit `label_id: null` missing-label bucket entry.
 * - When `expectedActiveLabelIds` is provided at an owning source boundary, every active label ID
 *   in the compiled group must be present (while preserving legitimate archived buckets).
 */
export function validateLabelBucketsContract(
  buckets: unknown,
  options?: LabelBucketsValidationOptions
): LabelProjectionFailure | null {
  if (!Array.isArray(buckets) || buckets.length === 0) {
    return unsupportedLabelProjection("This computer did not return session label group counts.");
  }

  const seenIds = new Set<string>();
  let hasNullBucket = false;

  for (const entry of buckets) {
    if (!entry || typeof entry !== "object") {
      return unsupportedLabelProjection("This computer returned a malformed label bucket entry.");
    }
    const labelId: unknown = Reflect.get(entry, "label_id");
    const total: unknown = Reflect.get(entry, "total");
    const archivedLabel: unknown = Reflect.get(entry, "archived_label");

    if (typeof total !== "number" || !Number.isSafeInteger(total) || total < 0) {
      return unsupportedLabelProjection("This computer returned an invalid label bucket count.");
    }

    if (labelId === null) {
      if (hasNullBucket) {
        return unsupportedLabelProjection(
          "This computer returned duplicate missing-label buckets."
        );
      }
      if (archivedLabel !== undefined) {
        return unsupportedLabelProjection(
          "This computer returned an invalid missing-label bucket."
        );
      }
      hasNullBucket = true;
      continue;
    }

    if (typeof labelId !== "string" || labelId.trim().length === 0 || labelId !== labelId.trim()) {
      return unsupportedLabelProjection("This computer returned an invalid label bucket ID.");
    }
    if (seenIds.has(labelId)) {
      return unsupportedLabelProjection("This computer returned duplicate label bucket IDs.");
    }
    if (archivedLabel !== undefined && !isValidArchivedBucketLabel(archivedLabel, labelId)) {
      return unsupportedLabelProjection(
        "This computer returned an invalid archived label bucket metadata entry."
      );
    }
    seenIds.add(labelId);
  }

  if (!hasNullBucket) {
    return unsupportedLabelProjection(
      "This computer omitted the missing-label bucket from session label group counts."
    );
  }

  if (options?.expectedActiveLabelIds) {
    for (const expectedId of options.expectedActiveLabelIds) {
      if (!seenIds.has(expectedId)) {
        return unsupportedLabelProjection(
          "This computer returned an incomplete session label bucket list."
        );
      }
    }
  }

  return null;
}

export function isValidLabelBucketsContract(
  buckets: unknown,
  options?: LabelBucketsValidationOptions
): boolean {
  return validateLabelBucketsContract(buckets, options) === null;
}

/**
 * Validates `label_buckets` for a known `(source, groupId)` boundary.
 * Sources lacking the grouping axis (`groupId === null`) do not return `label_buckets` and pass.
 */
export function validateSourceGroupedBuckets(
  buckets: unknown,
  source: Pick<SessionLabelSourceCatalog, "labels">,
  groupId: string | null
): LabelProjectionFailure | null {
  if (groupId === null) return null;
  return validateLabelBucketsContract(buckets, {
    expectedActiveLabelIds: expectedActiveGroupLabelIds(source, groupId),
  });
}

export function isValidSourceGroupedBuckets(
  buckets: unknown,
  source: Pick<SessionLabelSourceCatalog, "labels">,
  groupId: string | null
): boolean {
  return validateSourceGroupedBuckets(buckets, source, groupId) === null;
}

/**
 * Validates a List grouped-head catalog response against its owning source catalog:
 * - When `missingGroupingAxis` is false, validates the catalog page label contract and checks
 *   `label_buckets` against every active label ID in `(source, sourceGroupId)` plus `label_id: null`
 *   (preserving valid archived buckets and explicit zeros without transmitting expected IDs).
 * - When `missingGroupingAxis` is true, validates the base catalog page label contract and requires
 *   `page.total` to be a real non-negative safe integer (`>= 0`, including explicit `0`) rather than
 *   coercing an unknown total to `0`.
 */
export function validateSourceGroupedHeadPage(options: {
  query: SessionsQuery | undefined;
  page: SessionCatalogPageResponse;
  source: Pick<SessionLabelSourceCatalog, "labels">;
  sourceGroupId: string | null;
  missingGroupingAxis: boolean;
}): LabelProjectionFailure | null {
  const { query, page, source, sourceGroupId, missingGroupingAxis } = options;
  if (missingGroupingAxis) {
    const baseFailure = validateSessionCatalogPageLabelContract(query, page);
    if (baseFailure) return baseFailure;
    const total = page.page.total;
    if (typeof total !== "number" || !Number.isSafeInteger(total) || total < 0) {
      return unsupportedLabelProjection(
        "This computer did not return a valid session total for this label group."
      );
    }
    return null;
  }
  const expectedActiveLabelIds =
    sourceGroupId !== null ? expectedActiveGroupLabelIds(source, sourceGroupId) : undefined;
  const pageFailure = validateSessionCatalogPageLabelContract(
    query,
    page,
    expectedActiveLabelIds !== undefined ? { expectedActiveLabelIds } : undefined
  );
  if (pageFailure) return pageFailure;
  if (sourceGroupId !== null) {
    return validateSourceGroupedBuckets(page.label_buckets, source, sourceGroupId);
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
  page: SessionCatalogPageResponse,
  options?: LabelBucketsValidationOptions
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
  if (query?.label_group_by) {
    const bucketsFailure = validateLabelBucketsContract(page.label_buckets, options);
    if (bucketsFailure) return bucketsFailure;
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
  page: SessionCatalogPageResponse,
  options?: LabelBucketsValidationOptions
): boolean {
  return validateSessionCatalogPageLabelContract(query, page, options) === null;
}

export function validateSessionFacetsLabelContract(
  query: SessionsQuery | undefined,
  facets: { label_catalog_revision?: string; label_buckets?: unknown },
  options?: LabelBucketsValidationOptions
): LabelProjectionFailure | null {
  if (!hasScopedLabelQuery(query)) return null;
  const revisionFailure = validateLabelRevision(
    query?.label_catalog_revision,
    facets.label_catalog_revision
  );
  if (revisionFailure) return revisionFailure;
  if (query?.label_group_by) {
    const bucketsFailure = validateLabelBucketsContract(facets.label_buckets, options);
    if (bucketsFailure) return bucketsFailure;
  }
  return null;
}
