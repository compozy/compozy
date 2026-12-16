/**
 * Shared frontier-readiness contract for Together combined reads (`_spec.md:224`, `US-009.AC-2`).
 *
 * A participating online source whose first page has not yet settled has an unknown sort frontier
 * and is never treated as exhausted: sibling sources may not emit rows, cards, totals, or selection
 * past it until it produces a comparable page, confirms exhaustion, or settles into a real
 * failure/offline state (which releases healthy siblings marked partial).
 */
export interface TogetherSourceFrontierState {
  /** True when the source is an active online participant (not offline, not skipped/emptyRemoteMatch). */
  online: boolean;
  /** True when the source failed, was denied, or was excluded into partial availability. */
  failed?: boolean;
  /** True once the source's first page has settled with a valid payload (including an empty exhausted page). */
  hasSettledHead: boolean;
}

/**
 * Returns `true` when one Together source's frontier is known for prefix merging:
 * - Non-online (offline/skipped) and failed/denied sources do not hold back healthy siblings.
 * - An active online source with a pending first page returns `false` (unknown frontier).
 */
export function isTogetherSourceFrontierKnown(source: TogetherSourceFrontierState): boolean {
  if (!source.online || source.failed) return true;
  return source.hasSettledHead;
}

/**
 * Returns `true` only when every participating source has a known frontier (comparable head,
 * confirmed exhaustion, offline cache, or settled failure/denial).
 */
export function areAllTogetherSourceFrontiersKnown(
  sources: readonly TogetherSourceFrontierState[]
): boolean {
  return sources.every(isTogetherSourceFrontierKnown);
}
