import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { type SharedLabelChoice, type SharedLabelFacet } from "./session-labels-model";
import type {
  SessionLabelBucket,
  SessionLabelPayload,
  SessionLabelRef,
} from "./session-labels-types";
/**
 * Discriminated column identity for Kanban label columns (`_spec.md` §Web state).
 * Kept completely separate from runtime `SessionBoardColumnId` so status and label IDs can never collide.
 */
export interface SessionBoardLabelColumnIdentity {
  kind: "label";
  groupRef: SessionLabelRef;
  /** Shared choice anchor key (`computer:profile:id`) or `"none"` for `No {group}`. */
  key: string;
  /** Local/anchor bucket ID, or `null` for `No {group}`. */
  bucketId: string | null;
  label: string;
  /** Server-folded `name_key` of the anchor label (`_dx.md:26`), never recomputed via JS lowercasing. */
  nameKey?: string;
  color: string | null;
  archived: boolean;
  /** Exact matching root count across responding sources (`undefined` while loading). */
  count: number | undefined;
  /** Source key -> source's own label ID (or `null` when missing on that source). */
  sourceLabelId: ReadonlyMap<string, string | null>;
}

/**
 * Builds the dynamic horizontal Kanban columns for one label group (`_uiux.md` §F):
 * all active values (including empty columns as drop targets), then used archived values,
 * then the final `No {group}` destination.
 */
export function buildBoardLabelColumns(
  options: {
    facet: SharedLabelFacet;
    groupRef: SessionLabelRef;
    sourceBuckets?: ReadonlyMap<string, readonly SessionLabelBucket[]>;
    missingAxisTotals?: ReadonlyMap<string, number>;
  },
  locale: Locale = getLocale()
): SessionBoardLabelColumnIdentity[] {
  const { facet, groupRef, sourceBuckets, missingAxisTotals } = options;
  const countsBySourceLabel = new Map<string, number>();
  const extraArchived: Array<{ sourceKey: string; label: SessionLabelPayload; total: number }> = [];
  let missingCount = 0;
  const hasAnyCounts = sourceBuckets !== undefined && sourceBuckets.size > 0;

  if (sourceBuckets) {
    for (const [sk, buckets] of sourceBuckets) {
      for (const bucket of buckets) {
        if (bucket.label_id === null) {
          missingCount += bucket.total;
        } else {
          countsBySourceLabel.set(`${sk}\u0000${bucket.label_id}`, bucket.total);
          if (bucket.archived_label && bucket.total > 0) {
            extraArchived.push({
              sourceKey: sk,
              label: bucket.archived_label,
              total: bucket.total,
            });
          }
        }
      }
    }
  }
  if (missingAxisTotals) {
    for (const total of missingAxisTotals.values()) missingCount += total;
  }

  const columns: SessionBoardLabelColumnIdentity[] = [];
  const seenArchived = new Set<string>();

  const toColumn = (choice: SharedLabelChoice): SessionBoardLabelColumnIdentity | null => {
    let total = 0;
    const sourceLabelId = new Map<string, string | null>();
    for (const [sk, entry] of choice.bySource) {
      sourceLabelId.set(sk, entry.label.id);
      total += countsBySourceLabel.get(`${sk}\u0000${entry.label.id}`) ?? 0;
      if (choice.archived) seenArchived.add(`${sk}\u0000${entry.label.id}`);
    }
    // Archived columns appear only when at least one matching root uses them.
    if (choice.archived && total === 0) return null;
    return {
      kind: "label",
      groupRef,
      key: `${choice.anchor.computerId}:${choice.anchor.profileId}:${choice.anchor.id}`,
      bucketId: choice.anchor.id,
      label: choice.label.name,
      nameKey: choice.label.name_key,
      color: choice.label.color,
      archived: choice.archived,
      count: hasAnyCounts ? total : undefined,
      sourceLabelId,
    };
  };

  for (const choice of facet.options) {
    const column = toColumn(choice);
    if (column) columns.push(column);
  }

  for (const item of extraArchived) {
    const key = `${item.sourceKey}\u0000${item.label.id}`;
    if (seenArchived.has(key)) continue;
    seenArchived.add(key);
    columns.push({
      kind: "label",
      groupRef,
      key: `archived:${item.sourceKey}:${item.label.id}`,
      bucketId: item.label.id,
      label: item.label.name,
      nameKey: item.label.name_key,
      color: item.label.color,
      archived: true,
      count: item.total,
      sourceLabelId: new Map([[item.sourceKey, item.label.id]]),
    });
  }

  const missingMap = new Map<string, string | null>();
  for (const sk of facet.bySource.keys()) missingMap.set(sk, null);
  columns.push({
    kind: "label",
    groupRef,
    key: "none",
    bucketId: null,
    label: m.session_list_no_value(
      { value: facet.group?.name ?? m.session_list_label({}, { locale }) },
      { locale }
    ),
    color: null,
    archived: false,
    count: hasAnyCounts ? missingCount : undefined,
    sourceLabelId: missingMap,
  });

  return columns;
}
