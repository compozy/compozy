import type { Locale } from "@compozy/i18n";
import * as list from "@compozy/i18n/messages/session_list";
import * as sidebar from "@compozy/i18n/messages/session_sidebar";
import * as shell from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Button, CommandGroup, Empty } from "@compozy/ui";
import { AlertCircle, SearchX } from "@compozy/ui/icons";

import {
  searchedWords,
  sessionSearchFilterProblem,
  SessionSearchSkeleton,
  type SessionSearchResults,
} from "@/systems/session";

import { paletteResultGroupClass } from "../lib/palette-view-inset";
import { keepEnterKey } from "./os-command-palette-focus";
import { OsPaletteRetryButton } from "./os-palette-retry-button";

export interface OsPaletteSessionSearchEmptyProps extends Pick<
  SessionSearchResults,
  "failed" | "refused" | "settled"
> {
  /** How the search read each filter. */
  filters: SessionSearchResults["query"]["filters"];
  query: string;
  /** Absent without a filter. */
  onClearFilters?: () => void;
  /** Searches again after a failure. */
  onRetry: () => void;
}

/** What is wrong with the first filter that the search can not apply. */
function filterProblem(
  filters: OsPaletteSessionSearchEmptyProps["filters"],
  locale: Locale
): string | undefined {
  return filters.flatMap(filter => sessionSearchFilterProblem(filter, locale) ?? [])[0];
}

function ClearFilters({ onClick }: { onClick: () => void }) {
  const locale = useLocale();
  return (
    <Button
      data-testid="os-palette-session-clear-filters"
      onClick={onClick}
      onKeyDown={keepEnterKey}
      size="sm"
      type="button"
      variant="outline"
    >
      {sidebar.session_sidebar_clear_filters({}, { locale })}
    </Button>
  );
}

/**
 * No rows: the search still runs, it failed or refused the text, a filter names nothing, or no
 * session has the text.
 */
export function OsPaletteSessionSearchEmpty({
  failed,
  filters,
  onClearFilters,
  onRetry,
  query,
  refused,
  settled,
}: OsPaletteSessionSearchEmptyProps) {
  const locale = useLocale();
  if (failed && !refused) {
    return (
      <Empty
        action={
          <OsPaletteRetryButton
            onRetry={onRetry}
            testId="os-palette-session-search-retry"
            variant="outline"
          />
        }
        className="pb-16"
        icon={AlertCircle}
        role="status"
        title={sidebar.session_sidebar_couldnt_load_sessions({}, { locale })}
      />
    );
  }
  if (!settled && !refused) {
    return (
      <div className="px-2 py-3">
        <CommandGroup
          className={paletteResultGroupClass}
          heading={list.session_list_in_messages({}, { locale })}
        >
          <SessionSearchSkeleton />
        </CommandGroup>
      </div>
    );
  }
  return (
    <Empty
      action={onClearFilters ? <ClearFilters onClick={onClearFilters} /> : undefined}
      className="pb-16"
      icon={SearchX}
      role="status"
      title={
        refused
          ? list.session_list_search_refused({}, { locale })
          : (filterProblem(filters, locale) ??
            shell.shell_no_sessions_match({ query: searchedWords(query) }, { locale }))
      }
    />
  );
}

/**
 * Filters alone find nothing. The view names a value that no search can apply, or asks for the word
 * that the filters narrow.
 */
export function OsPaletteSessionSearchNeedsWord({
  filters,
  onClearFilters,
}: Pick<OsPaletteSessionSearchEmptyProps, "filters"> & {
  onClearFilters: () => void;
}) {
  const locale = useLocale();
  return (
    <Empty
      action={<ClearFilters onClick={onClearFilters} />}
      className="pb-16"
      icon={SearchX}
      role="status"
      title={filterProblem(filters, locale) ?? list.session_list_search_add_a_word({}, { locale })}
    />
  );
}
