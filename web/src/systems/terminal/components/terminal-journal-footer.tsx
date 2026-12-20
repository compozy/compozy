import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";

export function TerminalJournalFooter({
  loadedCount,
  filterCount,
  emptyMatch,
  hasMore,
  isLoadingMore,
  onLoadMore,
}: {
  /** Rows loaded, or examined on a miss. Omit until the host has counted them. */
  loadedCount?: number;
  filterCount: number;
  /** True when filters are on and this page has no rows. */
  emptyMatch: boolean;
  hasMore: boolean;
  isLoadingMore: boolean;
  onLoadMore: () => void;
}) {
  const locale = useLocale();

  const filters =
    filterCount === 1 ? m.terminal_filter_2({}, { locale }) : m.terminal_filters({}, { locale });
  const summary =
    loadedCount === undefined
      ? `${filterCount} ${filters}`
      : emptyMatch
        ? m.terminal_loadedcount_value_loaded_filtercount_filters(
            {
              loadedCount: loadedCount.toLocaleString(locale),
              value:
                loadedCount === 1
                  ? m.terminal_row({}, { locale })
                  : m.terminal_rows({}, { locale }),
              filterCount,
              filters,
            },
            { locale }
          )
        : m.terminal_loadedcount_value_loaded_newest_first(
            {
              loadedCount: loadedCount.toLocaleString(locale),
              value:
                loadedCount === 1
                  ? m.terminal_row({}, { locale })
                  : m.terminal_rows({}, { locale }),
            },
            { locale }
          );

  return (
    <div className="flex min-h-11.5 flex-none flex-wrap items-center gap-x-3 gap-y-1.5 border-line border-t px-3.5 py-2.25">
      <span className="mr-auto text-eyebrow text-subtle" data-testid="terminal-journal-loaded">
        {summary}
      </span>
      {hasMore && !emptyMatch ? (
        <Button
          data-testid="terminal-journal-load-more"
          disabled={isLoadingMore}
          onClick={onLoadMore}
          size="sm"
          type="button"
          variant="ghost"
        >
          {m.terminal_load_older_rows({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}
