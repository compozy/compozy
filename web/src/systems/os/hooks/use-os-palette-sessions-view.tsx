import * as list from "@compozy/i18n/messages/session_list";
import * as shell from "@compozy/i18n/messages/shell";
import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { getLocale, type Locale } from "@compozy/i18n";
import { useState } from "react";

import { useDebouncedValue } from "@/hooks/use-debounced-input";
import { useProfileReadScope } from "@/systems/profiles";
import {
  sessionCatalogScopedFilters,
  SessionSearchNote,
  SessionSearchResultRow,
  useSessionAgentLabelOf,
  useSessionCatalog,
  useSessionSearch,
  type SessionSearchResults,
} from "@/systems/session";
import { useActiveWorkspace, type DataScope } from "@/systems/workspace";

import { OsPaletteSessionChips } from "../components/os-palette-session-chips";
import { OsPaletteSessionSearchEmpty } from "../components/os-palette-session-search-empty";
import { OsPaletteSessionRowsSkeleton } from "../components/os-palette-skeletons";
import { OsPaletteViewNote } from "../components/os-palette-view-note";
import {
  paletteSessionFilter,
  paletteSessionFilterChoices,
  paletteSessionFilterCounts,
  type PaletteSessionFilterId,
} from "../lib/palette-session-filters";
import { paletteSessionRowValue } from "../lib/palette-session-row-value";
import {
  projectPaletteListResults,
  projectPaletteMessageResults,
  projectPaletteTitleResults,
  type PaletteSearchResult,
  type ProjectPaletteSessionsOptions,
} from "../lib/palette-session-rows";
import { paletteFrameNoteClass } from "../lib/palette-view-inset";
import type {
  PaletteViewContent,
  PaletteViewControllerInput,
  PaletteViewRow,
} from "../lib/palette-view-registry";
import { useAttentionJump } from "./use-attention-jump";

const everyProject = () => ({ all_workspaces: true });

/**
 * The Sessions view: Herdr's navigator flow — filter, pick, land — inside the
 * palette (US-030).
 *
 * Order, tone and landing all come from the surfaces that already own them:
 * The daemon orders each page and each search, one row draws every session, and
 * `useAttentionJump` performs the switch-then-focus that
 * the bell and the sidebar perform. Breadth is the topbar globe, the same one
 * every session list follows.
 */
export function useOsPaletteSessionsView({
  query,
  searchAllProjects = false,
  onDismiss,
}: PaletteViewControllerInput): PaletteViewContent {
  const locale = useLocale();
  const text = useDebouncedValue(query.trim());
  const waiting = text !== query.trim();
  const searching = text !== "";
  const [filterId, setFilterId] = useState<PaletteSessionFilterId>("all");
  // Transient, like the sidebar's: the archive is a way of looking right now,
  // not a preference worth round-tripping through config.
  const [archived, setArchived] = useState(false);
  const profile = useProfileReadScope();
  const { registeredWorkspaces, dataScope } = useActiveWorkspace();
  const agentLabelOf = useSessionAgentLabelOf();
  const jumpToSession = useAttentionJump();
  // Breadth is the topbar globe's: a project, User (`@user`), or All projects.
  const scope: DataScope | null =
    searching && searchAllProjects && dataScope !== null ? { kind: "all" } : dataScope;
  const catalog = useSessionCatalog(
    dataScope,
    {
      include_health: true,
      limit: 100,
      sort: "navigator",
      ...paletteSessionFilterParams(filterId),
      ...(archived ? { archive: "only" as const } : {}),
    },
    !searching,
    { facets: true }
  );
  const search = useSessionSearch({
    text,
    local: scope === null ? null : sessionCatalogScopedFilters(scope, {}, profile.params),
    remote: scope === null ? null : everyProject,
  });
  const projection: ProjectPaletteSessionsOptions = {
    agentLabelOf,
    dataScope: scope,
    locale,
    ownerOf: profile.aggregate ? profile.ownerOf : undefined,
    query: text,
    workspaces: registeredWorkspaces,
  };
  const openResult = (result: PaletteSearchResult) => {
    onDismiss();
    jumpToSession({
      sessionId: result.sessionId,
      agentName: result.agentName,
      // Absent or empty is a User session.
      workspaceId: result.workspaceId,
      ...(result.computerId ? { computerId: result.computerId } : {}),
      ...(result.find ? { find: result.find } : {}),
    });
  };
  const scopeKey = scope?.kind === "all" ? "all-workspaces" : "workspace";

  const shared = { filterId, locale, openResult, projection, scopeKey, setFilterId, waiting };
  return searching
    ? searchContent({ ...shared, search })
    : browseContent({ ...shared, archived, catalog, setArchived });
}

interface SessionsViewState {
  filterId: PaletteSessionFilterId;
  locale: Locale;
  openResult: (result: PaletteSearchResult) => void;
  projection: ProjectPaletteSessionsOptions;
  scopeKey: string;
  setFilterId: (filterId: PaletteSessionFilterId) => void;
  /** The field has a newer text than the rows. */
  waiting: boolean;
}

/** The sessions of the scope, page by page, while the field is empty. */
function browseContent({
  archived,
  catalog,
  filterId,
  locale,
  openResult,
  projection,
  scopeKey,
  setArchived,
  setFilterId,
  waiting,
}: SessionsViewState & {
  archived: boolean;
  catalog: PaletteSessionCatalog;
  setArchived: (archived: boolean) => void;
}): PaletteViewContent {
  const counts = paletteSessionCounts(catalog.facets);
  const rowsStale = catalog.loading || catalog.placeholder || waiting;
  const loading = rowsStale || catalog.paging;
  return {
    rows: [
      ...resultRows(projectPaletteListResults(catalog.sessions, projection), {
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
    // Nothing to show yet and the read is out: the rows' own shape, never a sentence about them.
    empty: loading ? (
      <OsPaletteSessionRowsSkeleton
        className="px-2 py-3"
        label={m.shell_commands_loading_sessions({}, { locale })}
      />
    ) : (
      <OsPaletteViewNote placement="empty">
        {emptySessionsMessage(
          { filterId, allWorkspaces: projection.dataScope?.kind === "all", archived },
          locale
        )}
      </OsPaletteViewNote>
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

/** The results of a text: the titles that match, then the sessions where a message does. */
function searchContent({
  filterId,
  locale,
  openResult,
  projection,
  scopeKey,
  search,
  setFilterId,
  waiting,
}: SessionsViewState & { search: SessionSearchResults }): PaletteViewContent {
  const titles = projectPaletteTitleResults(search, projection);
  const messages = projectPaletteMessageResults(search, projection);
  const counts = paletteSessionFilterCounts(
    [...titles, ...messages].map(result => result.view),
    locale
  );
  // A state that these results do not have cannot hide them.
  const offered = paletteSessionFilterChoices(counts, "all");
  const filter = offered.find(choice => choice.id === filterId) ?? paletteSessionFilter("all");
  const inState = (result: PaletteSearchResult) => filter.matches(result.view, locale);
  const busy = waiting || search.stale;
  const rows = [
    ...resultRows(titles.filter(inState), {
      busy,
      group: shell.shell_sessions({}, { locale }),
      openResult,
    }),
    ...resultRows(messages.filter(inState), {
      busy,
      group: list.session_list_in_messages({}, { locale }),
      openResult,
    }),
  ];
  return {
    rows,
    header:
      offered.length === 0 ? null : (
        <OsPaletteSessionChips
          counts={counts}
          filterId={filter.id}
          filters={offered}
          onFilterChange={setFilterId}
        />
      ),
    empty: (
      <OsPaletteSessionSearchEmpty
        failed={search.failed}
        query={projection.query}
        settled={search.settled}
      />
    ),
    notice: (
      <SessionSearchNote
        className={paletteFrameNoteClass}
        index={search.index}
        olderComputers={search.olderComputers}
      />
    ),
    note: null,
    resultCount: search.settled && !waiting ? rows.length : null,
    backHint: m.shell_commands_back({}, { locale }),
    // The rows of a new answer start at the first one, as a new text does.
    resetKey: `search:${filter.id}:${scopeKey}:${search.pending || search.stale}`,
    onEmptyQueryBackspace: () => false,
  };
}

function resultRows(
  results: readonly PaletteSearchResult[],
  {
    busy,
    group,
    openResult,
  }: {
    busy: boolean;
    group: string;
    openResult: (result: PaletteSearchResult) => void;
  }
): PaletteViewRow[] {
  return results.map(result => {
    const kind = result.find ? "message" : "session";
    return {
      value: paletteSessionRowValue(result),
      testId: `os-palette-${kind}-view-${result.sessionId}`,
      group,
      disabled: busy,
      node: <SessionSearchResultRow result={result.view} size="view" />,
      onSelect: () => {
        if (!busy) openResult(result);
      },
    };
  });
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

function paletteSessionFilterParams(filter: PaletteSessionFilterId) {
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
