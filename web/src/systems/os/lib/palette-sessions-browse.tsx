import * as shell from "@compozy/i18n/messages/shell";
import * as m from "@compozy/i18n/messages/shell_commands";
import { getLocale, type Locale } from "@compozy/i18n";
import { Empty } from "@compozy/ui";
import { MessagesSquare } from "@compozy/ui/icons";

import type { useSessionCatalog } from "@/systems/session";

import { OsPaletteSessionChips } from "../components/os-palette-session-chips";
import { OsPaletteSessionRowsSkeleton } from "../components/os-palette-skeletons";
import { OsPaletteViewNote } from "../components/os-palette-view-note";
import {
  paletteSessionFilter,
  paletteSessionFilterChoices,
  type PaletteSessionFilterId,
} from "./palette-session-filters";
import type { PaletteSearchResult } from "./palette-session-rows";
import { paletteSearchRows, type PaletteSessionsRows } from "./palette-search-rows";
import type { PaletteViewContent, PaletteViewRow } from "./palette-view-registry";

/** The sessions of the scope, page by page, while the field is empty. */
export function paletteSessionsBrowseContent({
  archived,
  catalog,
  filterId,
  locale,
  openResult,
  projection,
  results,
  scopeKey,
  setArchived,
  setFilterId,
  waiting,
}: PaletteSessionsRows & {
  archived: boolean;
  catalog: PaletteSessionCatalog;
  results: readonly PaletteSearchResult[];
  setArchived: (archived: boolean) => void;
}): PaletteViewContent {
  const counts = paletteSessionCounts(catalog.facets);
  const rowsStale = catalog.loading || catalog.placeholder || waiting;
  const loading = rowsStale || catalog.paging;
  return {
    rows: [
      ...paletteSearchRows(results, {
        busy: rowsStale,
        group: shell.shell_sessions({}, { locale }),
        openResult,
      }),
      ...paletteSessionPageRows({ ...catalog, paging: loading }, locale),
    ],
    header: (
      <OsPaletteSessionChips
        filterId={filterId}
        filters={paletteSessionFilterChoices(counts, filterId)}
        counts={counts}
        archived={archived}
        onFilterChange={setFilterId}
        onArchivedChange={setArchived}
      />
    ),
    awaitingRows: loading,
    // Nothing to show yet and the read is out: the rows' own shape, never a sentence about them.
    empty: loading ? (
      <OsPaletteSessionRowsSkeleton
        className="px-2 py-3"
        label={m.shell_commands_loading_sessions({}, { locale })}
      />
    ) : (
      <Empty
        className="pb-16"
        icon={MessagesSquare}
        role="status"
        title={emptySessionsMessage(
          { filterId, allWorkspaces: projection.dataScope?.kind === "all", archived },
          locale
        )}
      />
    ),
    // The note says "Loading sessions…" only under rows already on screen (a page or a search
    // still coming); with none yet, the placeholder above is the whole story.
    note: paletteSessionsNote(
      { ...catalog, paging: loading && catalog.sessions.length > 0 },
      catalog.sessions.length,
      locale
    ),
    backHint:
      filterId === "all"
        ? m.shell_commands_back({}, { locale })
        : m.shell_commands_clear_filter({}, { locale }),
    resetKey: `${filterId}:${scopeKey}:${archived}`,
    onEmptyQueryBackspace: () => {
      if (filterId === "all") return false;
      setFilterId("all");
      return true;
    },
  };
}

function emptySessionsMessage(
  input: {
    filterId: PaletteSessionFilterId;
    allWorkspaces: boolean;
    archived: boolean;
  },
  locale: Locale = getLocale()
): string {
  if (input.filterId === "all" && input.archived)
    return m.shell_commands_no_archived_sessions_yet({}, { locale });
  if (input.filterId === "all" && input.allWorkspaces)
    return m.shell_commands_no_sessions_across_projects_yet({}, { locale });
  return paletteSessionFilter(input.filterId).emptyMessage(locale);
}

export function paletteSessionFilterParams(filter: PaletteSessionFilterId) {
  if (filter === "needs-you") return { attention: true };
  if (filter === "working") return { badge: "running" };
  if (filter === "finished") return { badge: "done" };
  if (filter === "idle") return { badge: "idle" };
  return {};
}

type PaletteSessionCatalog = ReturnType<typeof useSessionCatalog>;

function paletteSessionCounts(facets: PaletteSessionCatalog["facets"]) {
  return facets
    ? {
        all: facets.all,
        "needs-you": facets.needs_you,
        working: facets.working,
        finished: facets.finished,
        idle: facets.idle,
      }
    : undefined;
}

function paletteSessionPageRows(
  catalog: PaletteSessionCatalog,
  locale: Locale = getLocale()
): PaletteViewRow[] {
  const rows: PaletteViewRow[] = [];
  if (catalog.hasMore)
    rows.push({
      value: "sessions:load-more",
      testId: "os-palette-sessions-load-more",
      node: catalog.paging
        ? m.shell_commands_loading_sessions_2({}, { locale })
        : m.shell_commands_load_more_sessions({}, { locale }),
      disabled: catalog.paging,
      onSelect: catalog.loadMore,
    });
  if (catalog.failed)
    rows.push({
      value: "sessions:retry",
      testId: "os-palette-sessions-retry",
      node: m.shell_commands_retry_loading_sessions({}, { locale }),
      onSelect: catalog.retry,
    });
  return rows;
}

function paletteSessionsNote(
  catalog: PaletteSessionCatalog,
  visibleCount: number,
  locale: Locale = getLocale()
) {
  if (!catalog.paging && !catalog.failed && !catalog.hasMore) return null;
  return (
    <OsPaletteViewNote>
      {catalog.paging ? m.shell_commands_loading_sessions_3({}, { locale }) : ""}
      {catalog.failed ? m.shell_commands_couldnt_load_sessions({}, { locale }) : ""}
      {visibleCount === 1
        ? m.shell_commands_1_session_loaded({}, { locale })
        : visibleCount > 0
          ? m.shell_commands_sessions_loaded(
              {
                visibleCount: visibleCount.toLocaleString(locale),
              },
              { locale }
            )
          : null}
    </OsPaletteViewNote>
  );
}
