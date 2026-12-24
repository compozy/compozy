import type { Locale } from "@compozy/i18n";

import type { SessionPayload } from "../types";
import type { SessionListSort } from "./session-list-preferences";
import {
  compareSessionThreadSortKeys,
  sessionThreadSortKey,
  type SessionThreadSortKey,
} from "./session-thread-sort";

/** One profile's loaded Always-on pages on one computer. */
export interface AlwaysOnProfilePages {
  /** The profile's continuation key (`sourceCatalogKey`). */
  sk: string;
  profileId: string;
  computerId: string;
  sessions: readonly SessionPayload[];
  nextCursor: string | null;
}

/**
 * The Always-on shelf's rows across one computer's profiles, merged in the window sort (US-007
 * AC-2). The shelf lists mains alone, so each row is its own unit. A profile with more pages may
 * still hold rows that sort before another profile's loaded ones, so the merge stops at the
 * earliest last row among those profiles, and `next` names the profile whose cursor reads on.
 */
export function mergeAlwaysOnProfilePages(
  profiles: readonly AlwaysOnProfilePages[],
  sort: SessionListSort,
  locale: Locale
): { sessions: SessionPayload[]; next: { sk: string; cursor: string } | null } {
  const keyed: { session: SessionPayload; key: SessionThreadSortKey }[] = [];
  let next: { sk: string; cursor: string } | null = null;
  let tail: SessionThreadSortKey | null = null;
  for (const profile of profiles) {
    let last: SessionThreadSortKey | null = null;
    for (const session of profile.sessions) {
      const key = sessionThreadSortKey(
        { owner: session, profileId: profile.profileId, computerId: profile.computerId },
        sort,
        locale
      );
      keyed.push({ session, key });
      if (!last || compareSessionThreadSortKeys(key, last) > 0) last = key;
    }
    if (!profile.nextCursor) continue;
    // A profile with more pages and nothing loaded yet reads on first and cuts nothing.
    if (!next || (tail && (!last || compareSessionThreadSortKeys(last, tail) < 0))) {
      next = { sk: profile.sk, cursor: profile.nextCursor };
      tail = last;
    }
  }
  keyed.sort((left, right) => compareSessionThreadSortKeys(left.key, right.key));
  const cut = tail;
  const shown = cut
    ? keyed.filter(entry => compareSessionThreadSortKeys(entry.key, cut) <= 0)
    : keyed;
  return { sessions: shown.map(entry => entry.session), next };
}
