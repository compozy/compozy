import { useInfiniteQuery, useMutation, useQuery } from "@tanstack/react-query";
import { browserQueries } from "../lib/query-options";
import { browserApi } from "../adapters/browser-api";
import type { BrowserScope, BrowserJournalFilters, BrowserLogFilters } from "../types";
export function useBrowserJournal(
  scope: BrowserScope,
  filters: BrowserJournalFilters = {},
  enabled = true
) {
  const query = useInfiniteQuery({
    ...browserQueries.journal(scope, filters),
    enabled: enabled && Boolean(scope.workspaceId),
  });
  const exportJournal = useMutation({
    mutationFn: (format: "markdown-zip" | "json-zip") =>
      browserApi.exportJournal(scope, filters, format),
    gcTime: 0,
  });
  return {
    ...query,
    entries: query.data?.pages.flatMap(page => page.entries ?? []) ?? [],
    exportJournal,
  };
}
export function useBrowserLogs(
  scope: BrowserScope,
  tabId: string,
  filters: BrowserLogFilters = {}
) {
  return useQuery(browserQueries.logs(scope, tabId, filters));
}
