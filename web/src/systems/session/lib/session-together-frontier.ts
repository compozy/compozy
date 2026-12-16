import type { ComputerId } from "@/lib/computer-scope";
import type { ComputerRead } from "@/systems/computers";
import type { ProfileScopeParams } from "@/systems/profiles";

import type { SessionLabelSourceCatalog, SessionLabelViewState } from "./session-labels-types";
import { hasActiveLabelFilters } from "./session-labels-view-state";

/**
 * Shared frontier-readiness and cursor-chain validation helpers for Together combined reads
 * (`_spec.md:224`, `US-009.AC-2`).
 *
 * - Frontier readiness: a participating online source whose first page or initial discovery
 *   (facets, profiles, project workspaces, or label catalog) has not yet settled has an
 *   unknown sort frontier and is never treated as exhausted; sibling sources may not emit rows,
 *   cards, totals, or selection past it until it produces a comparable page, confirms exhaustion,
 *   or settles into a real failure/offline state (which releases healthy siblings marked partial).
 *   Ordinary unfiltered reads without label constraints skip this hold (`_spec.md:220`).
 * - Cursor-chain validation: when already-loaded pages refetch after a membership edit, every
 *   continuation page's request cursor must match the refreshed `next_cursor` of its predecessor.
 *   From the first mismatch onward, stale tail pages are ignored and rebuilt from the refreshed
 *   predecessor so shifted boundary roots are never dropped.
 */
export interface TogetherSourceFrontierState {
  /** True when the source is an active online participant (not offline, not skipped/emptyRemoteMatch). */
  online: boolean;
  /** True when the source failed, was denied, or was excluded into partial availability. */
  failed?: boolean;
  /**
   * True when the source is online/connected in scope but initial discovery (facets, profiles,
   * project workspaces, or label definitions/catalog) is still pending (`#462`, `#463`).
   */
  discoveryPending?: boolean;
  /** True once the source's first page has settled with a valid payload (including an empty exhausted page). */
  hasSettledHead: boolean;
}

/**
 * Returns `true` when one Together source's frontier is known for prefix merging:
 * - Non-online (offline/skipped) and failed/denied sources do not hold back healthy siblings.
 * - An active online source with pending discovery or a pending first page returns `false`.
 */
export function isTogetherSourceFrontierKnown(source: TogetherSourceFrontierState): boolean {
  if (!source.online || source.failed) return true;
  if (source.discoveryPending) return false;
  return source.hasSettledHead;
}

/**
 * Shared predicate identifying label-constrained Together reads (`#473`, `#474`, `_spec.md:220`):
 * a label filter, label sort, label grouping, label column, or label bucket.
 * Ordinary unfiltered Together reads return `false` and keep immediate local rendering + cached
 * rows across transient refetch failures.
 */
export function isLabelConstrainedTogetherRead(options: {
  labelView?: SessionLabelViewState;
  hasLabelBucket?: boolean;
  includeGroupBy?: boolean;
  includeColumnGroup?: boolean;
}): boolean {
  const {
    labelView,
    hasLabelBucket = false,
    includeGroupBy = false,
    includeColumnGroup = false,
  } = options;
  return Boolean(
    hasLabelBucket ||
    (labelView &&
      (hasActiveLabelFilters(labelView) ||
        labelView.sortGroup !== null ||
        (includeGroupBy && labelView.groupBy !== null) ||
        (includeColumnGroup && labelView.columnGroup !== null)))
  );
}

/**
 * Three-value project-scope workspace match state for a remote computer (`#489`, `#494`):
 * - `"pending"`: initial workspace discovery has not settled yet -> hold label-constrained merge
 *   and do not enable remote session reads before matched IDs are known.
 * - `"confirmed_empty"`: workspaces settled with zero `repository_key` matches -> exclude this
 *   source immediately and ignore any other pending queries on it (profiles, definitions, catalog).
 * - `"matched"`: non-project scope, local computer, or settled remote with `>= 1` matched workspace.
 */
export type TogetherWorkspaceMatchState = "pending" | "matched" | "confirmed_empty";

export interface TogetherDiscoverySourceLike {
  key: ComputerId;
  isLocal: boolean;
  read: ComputerRead;
  profilesStatus?: "ok" | "loading" | "error" | "forbidden";
  workspacesLoading?: boolean;
  workspacesError?: boolean;
  matchedWorkspaceIds?: readonly string[] | null;
}

export interface TogetherDiscoveryCatalogLike {
  computerId: ComputerId;
  profileId: string;
  status: SessionLabelSourceCatalog["status"];
}

/**
 * Classifies one source's project-scope workspace match state into `"pending"`, `"matched"`, or
 * `"confirmed_empty"` (`#489`, `#494`).
 */
export function resolveTogetherWorkspaceMatchState(
  source: Pick<
    TogetherDiscoverySourceLike,
    "isLocal" | "read" | "workspacesLoading" | "workspacesError" | "matchedWorkspaceIds"
  >,
  projectScoped: boolean
): TogetherWorkspaceMatchState {
  if (!projectScoped || source.isLocal) return "matched";
  if (source.workspacesLoading) return "pending";
  if (source.matchedWorkspaceIds && source.matchedWorkspaceIds.length > 0) return "matched";
  if (source.read === "connecting") return "pending";
  if (
    source.matchedWorkspaceIds !== undefined &&
    source.matchedWorkspaceIds !== null &&
    source.matchedWorkspaceIds.length === 0 &&
    !source.workspacesError
  ) {
    return "confirmed_empty";
  }
  return "pending";
}

/**
 * Returns `true` when any in-scope online source still has pending discovery (initial facets /
 * `read === "connecting"`, profiles discovery, project workspace discovery, or a `"loading"`
 * label catalog), meaning its frontier is unknown and label-constrained Together merges must wait
 * (`#462`, `#463`, `#489`, `#494`, `_spec.md:224`). Sources with `"confirmed_empty"` workspace
 * match are excluded immediately and their irrelevant pending queries never hold local rows.
 */
export function hasPendingTogetherDiscovery(options: {
  sources: readonly TogetherDiscoverySourceLike[];
  localLens?: ProfileScopeParams;
  labelCatalogs?: readonly TogetherDiscoveryCatalogLike[];
  projectScoped?: boolean;
}): boolean {
  const { sources, localLens, labelCatalogs, projectScoped = false } = options;
  const concreteLocalProfile =
    localLens && "profile" in localLens && localLens.profile ? localLens.profile : null;
  return sources.some(src => {
    const online = src.read === "ok" || src.read === "connecting";
    if (!online) return false;
    const matchState = resolveTogetherWorkspaceMatchState(src, projectScoped);
    if (matchState === "confirmed_empty") return false;
    const discoveryPending =
      matchState === "pending" ||
      src.read === "connecting" ||
      src.profilesStatus === "loading" ||
      Boolean(
        labelCatalogs?.some(
          cat =>
            cat.computerId === src.key &&
            (!src.isLocal ||
              concreteLocalProfile === null ||
              cat.profileId === concreteLocalProfile) &&
            cat.status === "loading"
        )
      );
    return !isTogetherSourceFrontierKnown({
      online,
      failed: false,
      discoveryPending,
      hasSettledHead: !discoveryPending,
    });
  });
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

export interface TogetherCursorChainPage {
  /** Request cursor for this page (`undefined` for page 1 / head). */
  cursor: string | undefined;
  /** True when this page has settled with a valid response payload. */
  settled: boolean;
  /** Whether the settled response advertised another page (`page.has_more`). */
  hasMore: boolean;
  /** The settled response's `page.next_cursor`, or `null` when absent/empty. */
  nextCursor: string | null;
}

export interface TogetherCursorChainValidation {
  /**
   * Number of contiguous valid settled pages from page 1 (index 0) whose continuation cursors
   * match their refreshed predecessor's `next_cursor`. Callers must ignore any pages at index
   * `>= validPageCount` when concatenating rows, computing `lastPage`, or advertising `hasMore`.
   */
  validPageCount: number;
  /** True when any loaded continuation slot diverged from its predecessor's `next_cursor`. */
  mismatched: boolean;
  /**
   * Continuation cursors (`cursor` strings for pages 2+) to retain in state:
   * - Unchanged when `mismatched === false`.
   * - Truncated at the first mismatch and seeded with the refreshed predecessor's `nextCursor`
   *   (when non-null and not already present) so the tail rebuilds automatically from the new boundary.
   */
  nextCursors: string[];
}

/**
 * Validates one source's loaded page chain (`[head, cursor1, cursor2, ...]`) after refetches.
 * Stops at the first cursor mismatch against the refreshed predecessor's `next_cursor`, drops the
 * stale tail, and returns the replacement cursor chain starting from the refreshed predecessor.
 */
export function validateTogetherCursorChain(
  pages: readonly TogetherCursorChainPage[]
): TogetherCursorChainValidation {
  const existingCursors: string[] = [];
  for (let i = 1; i < pages.length; i++) {
    const cursor = pages[i]?.cursor;
    if (cursor) existingCursors.push(cursor);
  }
  const head = pages[0];
  if (!head || !head.settled) {
    return { validPageCount: 0, mismatched: false, nextCursors: existingCursors };
  }

  let validPageCount = 1;
  let expectedNext = head.hasMore && head.nextCursor ? head.nextCursor : null;
  const keptCursors: string[] = [];
  const seenCursors = new Set<string>();

  for (let i = 1; i < pages.length; i++) {
    const page = pages[i]!;
    const cursor = page.cursor ?? null;
    if (!cursor || cursor !== expectedNext || seenCursors.has(cursor)) {
      if (expectedNext && !seenCursors.has(expectedNext)) {
        keptCursors.push(expectedNext);
      }
      return { validPageCount, mismatched: true, nextCursors: keptCursors };
    }
    keptCursors.push(cursor);
    seenCursors.add(cursor);
    if (!page.settled) {
      for (let rest = i + 1; rest < pages.length; rest++) {
        const tailCursor = pages[rest]?.cursor;
        if (tailCursor && !seenCursors.has(tailCursor)) {
          keptCursors.push(tailCursor);
          seenCursors.add(tailCursor);
        }
      }
      return { validPageCount, mismatched: false, nextCursors: keptCursors };
    }
    validPageCount = i + 1;
    expectedNext = page.hasMore && page.nextCursor ? page.nextCursor : null;
  }

  return { validPageCount, mismatched: false, nextCursors: keptCursors };
}
