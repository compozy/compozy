import { useWindowQuery, useWindowQueryRefresh } from "@/hooks/use-window-query";
import { useInfiniteQuery, useMutation } from "@tanstack/react-query";
import { browserQueries } from "../lib/query-options";
import { browserApi } from "../adapters/browser-api";
import type { BrowserScope, BrowserJournalFilters, BrowserLogFilters } from "../types";
export function useBrowserJournal(
  scope: BrowserScope,
  filters: BrowserJournalFilters = {},
  enabled = true,
  exportFilters: BrowserJournalFilters = filters
) {
  const query = useInfiniteQuery({
    ...browserQueries.journal(scope, { limit: 100, ...filters }),
    enabled: enabled && Boolean(scope.workspaceId),
    ...useWindowQueryRefresh(),
  });
  const exportJournal = useMutation({
    mutationFn: (format: "markdown-zip" | "json-zip") =>
      browserApi.exportJournal(scope, exportFilters, format),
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
  return useWindowQuery(browserQueries.logs(scope, tabId, filters));
}
