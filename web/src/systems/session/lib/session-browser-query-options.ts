import { queryOptions } from "@tanstack/react-query";

import { browserApi, browserKeys, type BrowserHomeId, type BrowserScope } from "@/systems/browser";

const LIST_FRESH_MS = 30_000;
/** The daemon keeps at most this many closed tabs of one Browser. */
const REOPENABLE_LIMIT = 50;

/**
 * Every closed tab that the daemon can return to one Browser. The key starts with the key of the
 * Browser's closed tabs, so the catalog stream refreshes both.
 */
export function sessionReopenableTabsOptions(scope: BrowserScope, home: BrowserHomeId) {
  return queryOptions({
    queryKey: [...browserKeys.closedTabs(scope, home), REOPENABLE_LIMIT] as const,
    queryFn: ({ signal }) =>
      browserApi.list(scope, { closed: true, limit: REOPENABLE_LIMIT, session_id: home }, signal),
    staleTime: LIST_FRESH_MS,
    retry: false,
  });
}
