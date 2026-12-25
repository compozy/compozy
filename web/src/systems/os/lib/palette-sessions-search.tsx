import type { Locale } from "@compozy/i18n";
import * as list from "@compozy/i18n/messages/session_list";
import * as shell from "@compozy/i18n/messages/shell";
import * as m from "@compozy/i18n/messages/shell_commands";

import {
  SessionSearchNote,
  SessionSearchSuggestion,
  suggestionHeading,
  type SessionSearchCount,
  type SessionSearchResults,
  type SessionSearchSuggestionOption,
} from "@/systems/session";

import { OsPaletteSessionChips } from "../components/os-palette-session-chips";
import {
  OsPaletteSessionSearchEmpty,
  OsPaletteSessionSearchNeedsWord,
} from "../components/os-palette-session-search-empty";
import { OsPaletteChipsSkeleton } from "../components/os-palette-skeletons";
import { paletteSearchRows, type PaletteSessionsRows } from "./palette-search-rows";
import {
  paletteSessionFilter,
  paletteSessionFilterChoices,
  paletteSessionFilterCounts,
} from "./palette-session-filters";
import {
  projectPaletteMessageResults,
  projectPaletteTargetResults,
  projectPaletteTitleResults,
  type PaletteSearchResult,
  type ProjectPaletteSessionsOptions,
} from "./palette-session-rows";
import { paletteFrameNoteClass } from "./palette-view-inset";
import type { PaletteViewContent } from "./palette-view-registry";

/** The sessions that a text finds, in the order of their groups. */
export interface PaletteSearchGroups {
  readonly titles: readonly PaletteSearchResult[];
  readonly targets: readonly PaletteSearchResult[];
  readonly messages: readonly PaletteSearchResult[];
}

export function paletteSearchGroups(
  search: Pick<SessionSearchResults, "sessions" | "messages" | "targets" | "query">,
  projection: ProjectPaletteSessionsOptions
): PaletteSearchGroups {
  return {
    titles: projectPaletteTitleResults(search, projection),
    targets: projectPaletteTargetResults(search, projection),
    messages: projectPaletteMessageResults(search, projection),
  };
}

/** The results of a search: the titles that match, what the sessions used, then the sentences. */
export function paletteSessionsSearchContent({
  filterId,
  groups,
  locale,
  onClearFilters,
  openResult,
  projection,
  scopeKey,
  search,
  setFilterId,
  waiting,
}: PaletteSessionsRows & {
  groups: PaletteSearchGroups;
  /** Absent without a filter. */
  onClearFilters?: () => void;
  search: SessionSearchResults;
}): PaletteViewContent {
  const { titles, targets, messages } = groups;
  const counts = paletteSessionFilterCounts(
    [...titles, ...targets, ...messages].map(result => result.view),
    locale
  );
  // A state that these results do not have cannot hide them.
  const offered = paletteSessionFilterChoices(counts, "all");
  const filter = offered.find(choice => choice.id === filterId) ?? paletteSessionFilter("all");
  const group = (heading: string, results: readonly PaletteSearchResult[]) =>
    paletteSearchRows(
      results.filter(result => filter.matches(result.view, locale)),
      { busy: waiting || search.stale, group: heading, openResult }
    );
  const rows = [
    ...group(shell.shell_sessions({}, { locale }), titles),
    ...group(list.session_list_search_files_and_commands({}, { locale }), targets),
    ...group(list.session_list_in_messages({}, { locale }), messages),
  ];
  const awaiting = !search.settled && !search.failed;
  return {
    rows,
    header:
      offered.length === 0 ? (
        awaiting ? (
          <OsPaletteChipsSkeleton />
        ) : null
      ) : (
        <OsPaletteSessionChips
          counts={counts}
          filterId={filter.id}
          filters={offered}
          onFilterChange={setFilterId}
        />
      ),
    awaitingRows: awaiting,
    empty: (
      <OsPaletteSessionSearchEmpty
        failed={search.failed}
        filters={search.query.filters}
        onClearFilters={onClearFilters}
        onRetry={search.retry}
        query={projection.query}
        refused={search.refused}
        settled={search.settled}
      />
    ),
    notice: (
      <SessionSearchNote
        className={paletteFrameNoteClass}
        // Without rows, the empty state already says that the search failed or refused the text.
        filterProblems={
          search.refused && rows.length > 0
            ? [list.session_list_search_refused({}, { locale })]
            : []
        }
        incompleteComputers={search.incompleteComputers}
        index={search.refused || (search.failed && rows.length === 0) ? null : search.index}
        olderComputers={search.olderComputers}
        truncated={search.truncated}
      />
    ),
    note: null,
    resultCount: search.settled && !waiting ? rows.length : null,
    resultsTruncated: search.truncated,
    backHint: m.shell_commands_back({}, { locale }),
    // The rows of a new answer start at the first one, as a new text does.
    resetKey: `search:${filter.id}:${scopeKey}:${search.pending || search.stale}`,
    onEmptyQueryBackspace: () => false,
  };
}

/** Filters without a word: they narrow a search, and there is no search yet. */
export function paletteSessionsNeedWordContent(
  locale: Locale,
  filters: SessionSearchResults["query"]["filters"],
  onClearFilters: () => void
): PaletteViewContent {
  return {
    rows: [],
    header: null,
    empty: <OsPaletteSessionSearchNeedsWord filters={filters} onClearFilters={onClearFilters} />,
    note: null,
    backHint: m.shell_commands_back({}, { locale }),
    resetKey: "needs-word",
    onEmptyQueryBackspace: () => false,
  };
}

export interface PaletteFilterSuggestion {
  /** The identity of the row. */
  readonly value: string;
  readonly option: SessionSearchSuggestionOption;
  /** The search with this value. */
  readonly text: string;
  /** What that search finds. Absent while nothing can count it. */
  readonly found?: SessionSearchCount;
}

/** The values of the filter that the operator types, in the place of the results. */
export function paletteFilterSuggestionsContent(
  suggestions: readonly PaletteFilterSuggestion[],
  accept: (option: SessionSearchSuggestionOption) => void,
  locale: Locale
): PaletteViewContent {
  return {
    rows: suggestions.map(({ value, option, found }) => ({
      value,
      testId: `os-palette-filter-suggestion-${option.key}-${option.value}`,
      group: suggestionHeading(option.key, locale),
      oneLine: true,
      node: (
        <SessionSearchSuggestion
          count={found?.count ?? null}
          suggestion={option}
          truncated={found?.truncated}
        />
      ),
      onSelect: () => accept(option),
    })),
    header: null,
    empty: null,
    note: null,
    backHint: m.shell_commands_back({}, { locale }),
    resetKey: "suggestions",
    startsAtFirst: true,
    onEmptyQueryBackspace: () => false,
  };
}
