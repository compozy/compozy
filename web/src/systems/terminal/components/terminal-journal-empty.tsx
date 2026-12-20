import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { ScrollText, SearchX } from "@compozy/ui/icons";

import { Button, Empty } from "@compozy/ui";

export function TerminalJournalEmpty({
  filtered,
  examinedCount,
  hasMore,
  onLoadMore,
  onClearFilters,
  onOpenTerminal,
}: {
  filtered: boolean;
  /** Rows this query examined. Omit until the host has counted them. */
  examinedCount?: number;
  hasMore: boolean;
  onLoadMore: () => void;
  onClearFilters: () => void;
  onOpenTerminal?: () => void;
}) {
  const locale = useLocale();

  if (!filtered) {
    return (
      <Empty
        action={
          onOpenTerminal ? (
            <Button
              data-testid="terminal-journal-empty-open"
              onClick={onOpenTerminal}
              size="sm"
              type="button"
            >
              {m.terminal_open_a_terminal({}, { locale })}
            </Button>
          ) : undefined
        }
        className="px-6"
        data-testid="terminal-journal-empty"
        description={m.terminal_commands_from_every_terminal_in_this_project_land({}, { locale })}
        icon={ScrollText}
        title={m.terminal_nothing_has_run_here_yet({}, { locale })}
      />
    );
  }
  const title =
    examinedCount === undefined
      ? m.terminal_no_matches_in_the_rows_loaded({}, { locale })
      : m.terminal_no_matches_in_the_examinedcount_value_loaded(
          {
            examinedCount: examinedCount.toLocaleString(locale),
            value:
              examinedCount === 1
                ? m.terminal_row({}, { locale })
                : m.terminal_rows({}, { locale }),
          },
          { locale }
        );
  return (
    <Empty
      action={
        <>
          {hasMore ? (
            <Button onClick={onLoadMore} size="sm" type="button" variant="secondary">
              {m.terminal_load_older_rows({}, { locale })}
            </Button>
          ) : null}
          <Button onClick={onClearFilters} size="sm" type="button" variant="ghost">
            {m.terminal_clear_filters({}, { locale })}
          </Button>
        </>
      }
      className="px-6"
      data-testid="terminal-journal-filtered-empty"
      description={m.terminal_older_rows_load_on_demand_so_a_match({}, { locale })}
      icon={SearchX}
      title={title}
    />
  );
}
