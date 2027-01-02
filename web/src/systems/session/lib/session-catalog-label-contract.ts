import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import type { SessionLabelSourceCatalog } from "./session-labels-types";
import { sessionListWireLabelView } from "./session-list-query";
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
  actualRevision: string | undefined,
  locale: Locale
): LabelProjectionFailure | null {
  if (!expectedRevision) return null;
  const actual = actualRevision?.trim() ?? "";
  if (!actual) {
    return unsupportedLabelProjection(
      m.session_status_this_computer_did_not_return_the_requested_session({}, { locale })
    );
  }
  if (actual !== expectedRevision) {
    return {
      status: 409,
      code: "session_label_revision_mismatch",
      message: m.session_status_session_label_catalog_revision_changed_reloading({}, { locale }),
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
  options?: LabelBucketsValidationOptions,
  locale: Locale = getLocale()
): LabelProjectionFailure | null {
  if (!Array.isArray(buckets) || buckets.length === 0) {
    return unsupportedLabelProjection(
      m.session_status_this_computer_did_not_return_session_label_group({}, { locale })
    );
  }

  const seenIds = new Set<string>();
  let hasNullBucket = false;

  for (const entry of buckets) {
    if (!entry || typeof entry !== "object") {
      return unsupportedLabelProjection(
        m.session_status_this_computer_returned_a_malformed_label_bucket_entry({}, { locale })
      );
    }
    const labelId: unknown = Reflect.get(entry, "label_id");
    const total: unknown = Reflect.get(entry, "total");
    const archivedLabel: unknown = Reflect.get(entry, "archived_label");

    if (typeof total !== "number" || !Number.isSafeInteger(total) || total < 0) {
      return unsupportedLabelProjection(
        m.session_status_this_computer_returned_an_invalid_label_bucket_count({}, { locale })
      );
    }

    if (labelId === null) {
      if (hasNullBucket) {
        return unsupportedLabelProjection(
          m.session_status_this_computer_returned_duplicate_missing_label_buckets({}, { locale })
        );
      }
      if (archivedLabel !== undefined) {
        return unsupportedLabelProjection(
          m.session_status_this_computer_returned_an_invalid_missing_label_bucket({}, { locale })
        );
      }
      hasNullBucket = true;
      continue;
    }

    if (typeof labelId !== "string" || labelId.trim().length === 0 || labelId !== labelId.trim()) {
      return unsupportedLabelProjection(
        m.session_status_this_computer_returned_an_invalid_label_bucket_id({}, { locale })
      );
    }
    if (seenIds.has(labelId)) {
      return unsupportedLabelProjection(
        m.session_status_this_computer_returned_duplicate_label_bucket_ids({}, { locale })
      );
    }
    if (archivedLabel !== undefined && !isValidArchivedBucketLabel(archivedLabel, labelId)) {
      return unsupportedLabelProjection(
        m.session_status_this_computer_returned_an_invalid_archived_label_bucket({}, { locale })
      );
    }
    seenIds.add(labelId);
  }

  if (!hasNullBucket) {
    return unsupportedLabelProjection(
      m.session_status_this_computer_omitted_the_missing_label_bucket_from({}, { locale })
    );
  }

  if (options?.expectedActiveLabelIds) {
    for (const expectedId of options.expectedActiveLabelIds) {
      if (!seenIds.has(expectedId)) {
        return unsupportedLabelProjection(
          m.session_status_this_computer_returned_an_incomplete_session_label_bucket({}, { locale })
        );
      }
    }
  }

  return null;
}

export function isValidLabelBucketsContract(
  buckets: unknown,
  options?: LabelBucketsValidationOptions,
  locale: Locale = getLocale()
): boolean {
  return validateLabelBucketsContract(buckets, options, locale) === null;
}

/**
 * Validates `label_buckets` for a known `(source, groupId)` boundary.
 * Sources lacking the grouping axis (`groupId === null`) do not return `label_buckets` and pass.
 */
export function validateSourceGroupedBuckets(
  buckets: unknown,
  source: Pick<SessionLabelSourceCatalog, "labels">,
  groupId: string | null,
  locale: Locale = getLocale()
): LabelProjectionFailure | null {
  if (groupId === null) return null;
  return validateLabelBucketsContract(
    buckets,
    {
      expectedActiveLabelIds: expectedActiveGroupLabelIds(source, groupId),
    },
    locale
  );
}

export function isValidSourceGroupedBuckets(
  buckets: unknown,
  source: Pick<SessionLabelSourceCatalog, "labels">,
  groupId: string | null,
  locale: Locale
): boolean {
  return validateSourceGroupedBuckets(buckets, source, groupId, locale) === null;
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
export function validateSourceGroupedHeadPage(
  options: {
    query: SessionsQuery | undefined;
    page: SessionCatalogPageResponse;
    source: Pick<SessionLabelSourceCatalog, "labels">;
    sourceGroupId: string | null;
    missingGroupingAxis: boolean;
  },
  locale: Locale = getLocale()
): LabelProjectionFailure | null {
  const { query, page, source, sourceGroupId, missingGroupingAxis } = options;
  if (missingGroupingAxis) {
    const baseFailure = validateSessionCatalogPageLabelContract(query, page, undefined, locale);
    if (baseFailure) return baseFailure;
    const total = page.page.total;
    if (typeof total !== "number" || !Number.isSafeInteger(total) || total < 0) {
      return unsupportedLabelProjection(
        m.session_status_this_computer_did_not_return_a_valid_session({}, { locale })
      );
    }
    return null;
  }
  const expectedActiveLabelIds =
    sourceGroupId !== null ? expectedActiveGroupLabelIds(source, sourceGroupId) : undefined;
  const pageFailure = validateSessionCatalogPageLabelContract(
    query,
    page,
    expectedActiveLabelIds !== undefined ? { expectedActiveLabelIds } : undefined,
    locale
  );
  if (pageFailure) return pageFailure;
  if (sourceGroupId !== null) {
    return validateSourceGroupedBuckets(page.label_buckets, source, sourceGroupId, locale);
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
  requested: SessionsQuery | undefined,
  page: SessionCatalogPageResponse,
  options?: LabelBucketsValidationOptions,
  locale: Locale = getLocale()
): LabelProjectionFailure | null {
  // Check the view the read actually sent: a Pinned label read pages rows, or sends no view.
  const query = requested && { ...requested, label_view: sessionListWireLabelView(requested) };
  if (!hasScopedLabelQuery(query)) return null;
  const revisionFailure = validateLabelRevision(
    query?.label_catalog_revision,
    page.label_catalog_revision,
    locale
  );
  if (revisionFailure) return revisionFailure;

  const expectsThreadUnit =
    query?.label_view === "threads" || (query?.sort === "label" && query?.label_view !== "rows");
  if (expectsThreadUnit && page.page.unit !== "thread") {
    return unsupportedLabelProjection(
      m.session_status_this_computer_did_not_return_thread_grouped_session({}, { locale })
    );
  }
  if (query?.label_group_by) {
    const bucketsFailure = validateLabelBucketsContract(page.label_buckets, options, locale);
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
        m.session_status_this_computer_returned_a_session_without_label_root({}, { locale })
      );
    }
    if (requiresSortKey && !isValidLabelSortKey(session.label_sort_key, rootId)) {
      return unsupportedLabelProjection(
        m.session_status_this_computer_returned_a_label_sorted_session_without({}, { locale })
      );
    }
    ownersById.set(session.id, session);
  }

  for (const ancestor of page.ancestors ?? []) {
    const rootId = ancestor.label_root_id?.trim() ?? "";
    if (!rootId) {
      return unsupportedLabelProjection(
        m.session_status_this_computer_returned_an_ancestor_without_label_root({}, { locale })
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
          m.session_status_this_computer_returned_a_child_session_without_its({}, { locale })
        );
      }
      if (requiresSortKey && !isValidLabelSortKey(owner.label_sort_key, owner.id)) {
        return unsupportedLabelProjection(
          m.session_status_this_computer_returned_a_contextual_root_session_without({}, { locale })
        );
      }
    }
  }

  return null;
}

export function isValidSessionCatalogPageLabelContract(
  query: SessionsQuery | undefined,
  page: SessionCatalogPageResponse,
  options?: LabelBucketsValidationOptions,
  locale: Locale = getLocale()
): boolean {
  return validateSessionCatalogPageLabelContract(query, page, options, locale) === null;
}

export function validateSessionFacetsLabelContract(
  query: SessionsQuery | undefined,
  facets: { label_catalog_revision?: string; label_buckets?: unknown },
  options?: LabelBucketsValidationOptions,
  locale: Locale = getLocale()
): LabelProjectionFailure | null {
  if (!hasScopedLabelQuery(query)) return null;
  const revisionFailure = validateLabelRevision(
    query?.label_catalog_revision,
    facets.label_catalog_revision,
    locale
  );
  if (revisionFailure) return revisionFailure;
  if (query?.label_group_by) {
    const bucketsFailure = validateLabelBucketsContract(facets.label_buckets, options, locale);
    if (bucketsFailure) return bucketsFailure;
  }
  return null;
}
