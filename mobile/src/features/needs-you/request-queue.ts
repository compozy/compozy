import { parseTimestamp } from "@compozy/client-core";

import type { NeedsYouEntry } from "./needs-you-store";

/** Orders the requests from the oldest to the newest. */
export function byAge(left: NeedsYouEntry, right: NeedsYouEntry): number {
  const age =
    parseTimestamp(left.item.interaction.created_at) -
    parseTimestamp(right.item.interaction.created_at);
  return age !== 0 ? age : left.item.key.localeCompare(right.item.key);
}

/**
 * Adds the last known requests of the computers that the phone could not read. The data source
 * forgets its answers in the background, so a failed read after the return lists no request.
 */
export function withLastKnown(
  listed: readonly NeedsYouEntry[],
  last: readonly NeedsYouEntry[],
  unreadComputers: readonly { readonly id: string }[]
): NeedsYouEntry[] {
  const keys = new Set(listed.map(({ item }) => item.key));
  const unread = new Set(unreadComputers.map(({ id }) => id));
  const known = last.filter(({ item }) => unread.has(item.computerId) && !keys.has(item.key));
  return [...listed, ...known];
}
