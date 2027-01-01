import { type Locale, getLocale } from "@compozy/i18n";
import { createContext } from "react";

import type { SessionListFilters, SessionPayload } from "../types";
import type { SessionListShelf } from "./session-list-shelf";
import { buildSessionListThreads } from "./session-list-threads";

/** What the Pinned counts read from the Pinned read. */
interface PinnedCountRead {
  sessions: readonly SessionPayload[];
  loading?: boolean;
  more: boolean;
}

/** The Pinned read's page counts pins, each with the subtree it carries: pins past it show as "100+". */
export const SESSION_LIST_PINNED_LIMIT = 100;

/** The Pinned section's fold key among the list's group folds. */
export const SESSION_LIST_PINNED_FOLD_KEY = "pinned";

/**
 * True inside the Pinned section. A pinned row anywhere else (the archive, Later) carries a pin
 * mark instead, so its pin is visible while it waits to return.
 */
export const SessionListPinnedSectionContext = createContext(false);

/**
 * The shelves that read pins apart from their rows: the active list's Pinned tab, and the Pinned
 * shelf, whose toolbar toggle keeps counting them (BR-7). Both read the active population, so an
 * archived or parked pin is not listed.
 */
export function sessionListShelfReadsPins(shelf: SessionListShelf): boolean {
  return shelf === "active" || shelf === "pinned";
}

/**
 * Only the active shelf has a Pinned section, so only there do the list's own reads leave pinned
 * sessions out, with every session their pins carry: a pinned session's subtree shows once, in
 * Pinned, and returns to its group and folder on unpin. The archive and Later list them in place.
 */
export function sessionListPinnedExclusion(
  shelf: SessionListShelf
): Pick<SessionListFilters, "pinned"> {
  return shelf === "active" ? { pinned: "exclude" } : {};
}

/**
 * The Pinned section has rows, is still reading them, or has other pages, so an empty list below
 * it is not (yet) an empty list: "No sessions" never flashes before the pins arrive.
 */
export function sessionListHasPinnedRows(view: {
  pinned?: { sessions: readonly unknown[]; loading?: boolean; more?: boolean };
}): boolean {
  const pinned = view.pinned;
  return Boolean(pinned?.loading || pinned?.more) || (pinned?.sessions.length ?? 0) > 0;
}

/**
 * The Pinned read: the list's own filters over pinned sessions and the subtrees they carry, in the
 * operator's Pinned order (a new pin on top).
 */
export function sessionListPinnedFilters(groupFilters: SessionListFilters): SessionListFilters {
  const {
    // Pins and needs-you rows show every agent whatever the placement (#2471).
    instance_threads: _placement,
    include_ancestors: _ancestors,
    label_view: _labelView,
    label_sort_group: _labelSortGroup,
    label_sort_order: _labelSortOrder,
    label_group_by: _labelGroupBy,
    label_bucket: _labelBucket,
    ...filters
  } = groupFilters;
  return {
    ...filters,
    pinned: "only",
    sort: "pinned",
    limit: SESSION_LIST_PINNED_LIMIT,
  };
}

/**
 * The header count: a search narrows the rows, so a count would name what the search hides; past
 * the page, "100+". It counts pins: the sessions a pin carries list under it, uncounted.
 */
export function sessionListPinnedCount(
  pinned: PinnedCountRead,
  filtering: boolean,
  locale: Locale
): number | string | null {
  if (filtering) return null;
  const loaded = buildSessionListThreads(pinned.sessions, "", undefined, locale).length;
  return pinned.more ? `${Math.max(SESSION_LIST_PINNED_LIMIT, loaded)}+` : loaded;
}

/**
 * The Pinned toggle's count (#2136): the pins the read holds, past its page "99+" on the toggle.
 * None while the read is off (the archive, Later), loading, or narrowed by a search.
 */
export function sessionListPinnedToggleCount(
  pinned: PinnedCountRead | undefined,
  filtering: boolean,
  locale: Locale = getLocale()
): number | undefined {
  if (!pinned || pinned.loading || filtering) return undefined;
  const count = sessionListPinnedCount(pinned, false, locale);
  return typeof count === "number" ? count : SESSION_LIST_PINNED_LIMIT;
}
