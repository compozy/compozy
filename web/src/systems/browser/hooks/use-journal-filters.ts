import { useWindowQuery } from "@/hooks/use-window-query";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useState } from "react";
import { toast } from "@compozy/ui";
import { useDebouncedValue } from "@/hooks/use-debounced-input";
import { browserFeatureUnavailable, browserQueries } from "../lib/query-options";
import { saveBrowserFile } from "../lib/browser-download";
import type { BrowserScope } from "../types";
import type { ExportFormat, JournalFilters } from "../components/browser-journal-toolbar";
import { useBrowserJournal } from "./use-browser-journal";

export function useJournalFilters(
  scope: BrowserScope & { readOnly?: boolean },
  initial: JournalFilters
) {
  const locale = useLocale();
  const [filters, setFilters] = useState(initial);
  const { q, tab_id, session_id, actor_kind, kind, outcome, since, until } = filters;
  const query = useDebouncedValue(q?.trim() ?? "");
  const exportFilters: JournalFilters = {
    tab_id,
    session_id,
    actor_kind,
    kind,
    outcome,
    since,
    until,
    q: q?.trim() || undefined,
  };
  const applied = { ...exportFilters, q: q ? query || undefined : undefined };
  const journal = useBrowserJournal(scope, applied, true, exportFilters);
  const facets = useWindowQuery(browserQueries.facets(scope, applied));
  const noFacets = browserFeatureUnavailable(facets.error);
  const unsupported = browserFeatureUnavailable(journal.error);

  function download(format: ExportFormat) {
    const filename = "browser-journal.zip";
    journal.exportJournal.mutate(format, {
      onSuccess: blob => {
        saveBrowserFile(blob, filename);
        toast.success(m.browser_saved_filename({ filename }, { locale }));
      },
      onError: error => toast.error(error.message),
      onSettled: () => journal.exportJournal.reset(),
    });
  }

  function retry() {
    if (journal.isError) void journal.refetch();
    if (facets.isError && !noFacets) void facets.refetch();
  }
  return {
    journal,
    catalog: facets.data,
    controls: {
      filters,
      resultsKey: JSON.stringify(applied),
      onChange: setFilters,
      loading: journal.isPending,
      failed: journal.isError || (facets.isError && !noFacets),
      noFacets,
      unsupported,
      fetching: journal.isFetching,
      more: journal.hasNextPage,
      onMore: () => void journal.fetchNextPage({ cancelRefetch: false }),
      onRetry: retry,
      exporting: journal.exportJournal.isPending,
      // An export archive belongs to a single workspace and its artifact store.
      onExport:
        scope.readOnly || unsupported || scope.workspaceId === "global" ? undefined : download,
    },
  };
}
