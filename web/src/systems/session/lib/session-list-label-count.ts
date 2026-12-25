import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { type LabelBucketSpec } from "./session-list-label-buckets";

/**
 * Computes the effective section header count excluding unavailable profiles (`#212`).
 * Offline buckets never report cached match counts as live totals (`#250`, `#254`).
 */
export function labelBucketEffectiveCount(
  bucket: LabelBucketSpec,
  unavailableSpecKeys?: ReadonlySet<string>,
  healthyTotal?: number
): number | undefined {
  if (bucket.offline) return undefined;
  if (!unavailableSpecKeys || unavailableSpecKeys.size === 0) {
    return healthyTotal ?? bucket.count;
  }
  if (healthyTotal !== undefined) return healthyTotal;
  if (!bucket.countBySource || bucket.countBySource.size === 0) return undefined;
  let healthySum = 0;
  let healthySources = 0;
  for (const [sk, count] of bucket.countBySource) {
    if (unavailableSpecKeys.has(sk)) continue;
    healthySum += count;
    healthySources += 1;
  }
  return healthySources > 0 ? healthySum : undefined;
}

/** Accessible label for a single-computer label section header. */
export function formatLabelBucketAriaLabel(
  bucket: LabelBucketSpec,
  displayCount: number | undefined,
  partial = false,
  locale: Locale
): string {
  const base = bucket.archived
    ? m.session_list_name_archived({ name: bucket.name }, { locale })
    : bucket.name;
  if (bucket.offline) return m.session_list_base_cached_offline_matches({ base }, { locale });
  if (displayCount === undefined)
    return m.session_list_base_count_unavailable({ base }, { locale });
  return partial
    ? m.session_list_base_display_count_partial({ base, display_count: displayCount }, { locale })
    : `${base}, ${displayCount}`;
}
