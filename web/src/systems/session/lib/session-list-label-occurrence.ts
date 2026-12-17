import type { ComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";
import { findFacetByGroupRef, type SharedLabelFacet } from "./session-labels-model";
import type { SessionLabelRef } from "./session-labels-types";
import { threadVisibleOrder, type SessionThreadModel } from "./session-list-threads";
import type { SessionThreadFoldSet } from "./session-sidebar-scope";
import {
  sessionComputerOf,
  sessionOccurrenceKey,
  sessionOwnerKeyFor,
  withSessionComputer,
  withSessionOccurrence,
} from "./session-row-ref";

/**
 * A Multiple label group shows one root in every section of a label it carries. Each section
 * then needs its own occurrence key, so its rows select, focus and range independently.
 * A Single group and a missing group keep one row per session.
 */
export function isMultipleLabelGrouping(
  groupRef: SessionLabelRef | null | undefined,
  facet: SharedLabelFacet | undefined
): boolean {
  if (!groupRef) return false;
  if (facet && facet.mode !== "standalone") return facet.mode === "multiple";
  return groupRef.fallbackGroupMode === "multiple";
}

export function hasMultipleLabelSections(view: {
  labelView?: { groupBy?: SessionLabelRef | null } | null;
  labelSources?: { facets: readonly SharedLabelFacet[] } | null;
}): boolean {
  const ref = view.labelView?.groupBy;
  return isMultipleLabelGrouping(ref, findFacetByGroupRef(view.labelSources?.facets ?? [], ref));
}

/** The occurrence key one label section passes to all its rows; `null` when rows are unique. */
export function labelSectionOccurrenceKey(multiple: boolean, bucketKey: string): string | null {
  return multiple ? `label:${bucketKey}` : null;
}

/**
 * The selection key of one rendered row. A row inside a Multiple label section gets its
 * section's occurrence key. All other rows keep their real row key.
 */
export function sessionListOccurrenceRowKey(
  session: SessionPayload,
  computerId: ComputerId | undefined,
  occurrenceKey: string | null
): string {
  return sessionOccurrenceKey(sessionOwnerKeyFor(session, computerId), occurrenceKey);
}

export function sessionListOccurrenceSessions(
  sessions: readonly SessionPayload[],
  occurrenceKey: string | null,
  computerId?: ComputerId
): readonly SessionPayload[] {
  if (occurrenceKey === null) return sessions;
  return sessions.map(session =>
    withSessionOccurrence(
      withSessionComputer(session, computerId ?? sessionComputerOf(session)),
      occurrenceKey
    )
  );
}

/**
 * The section's visible row order as selection keys. A Multiple section maps each real row
 * key to its occurrence key, so range selection walks this section's copies only.
 */
export function sessionListOccurrenceThreadOrder(
  threads: readonly SessionThreadModel[],
  collapsedThreads: SessionThreadFoldSet,
  occurrenceKey: string | null
): string[] {
  const order = threadVisibleOrder(threads, collapsedThreads);
  if (occurrenceKey === null) return order;
  return order.map(key => sessionOccurrenceKey(key, occurrenceKey));
}

/**
 * The real row keys of a section whose occurrence keys are selected. Thread branches use
 * this to keep a selected child visible in its own section only.
 */
export function sessionListSelectedOwnerKeys(
  selectedIds: ReadonlySet<string> | undefined,
  sessions: readonly SessionPayload[],
  occurrenceKey: string | null
): ReadonlySet<string> | undefined {
  if (occurrenceKey === null || !selectedIds || selectedIds.size === 0) return selectedIds;
  const owned = new Set<string>();
  for (const session of sessions) {
    if (selectedIds.has(sessionListOccurrenceRowKey(session, undefined, occurrenceKey))) {
      owned.add(sessionOwnerKeyFor(session));
    }
  }
  return owned;
}
