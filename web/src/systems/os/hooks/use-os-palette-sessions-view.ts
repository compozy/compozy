import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { useDebouncedValue } from "@/hooks/use-debounced-input";
import { useProfileReadScope } from "@/systems/profiles";
import {
  canSearchSessions,
  searchFilterAuthor,
  sessionCatalogScopedFilters,
  sessionSearchFindText,
  sessionSearchText,
  useLinkedSearchScope,
  useSessionAgentLabelOf,
  useSessionCatalog,
  useSessionSearch,
  type SessionSearchFilterProps,
  type SessionSearchPreviewModel,
  type SessionSearchResults,
} from "@/systems/session";
import { destinationCopy, useActiveWorkspace, type DataScope } from "@/systems/workspace";

import type { PaletteSessionFilterId } from "../lib/palette-session-filters";
import { paletteSessionRowValue } from "../lib/palette-session-row-value";
import {
  projectPaletteListResults,
  type PaletteSearchResult,
  type ProjectPaletteSessionsOptions,
} from "../lib/palette-session-rows";
import {
  paletteSessionFilterParams,
  paletteSessionsBrowseContent,
} from "../lib/palette-sessions-browse";
import {
  paletteFilterSuggestionsContent,
  paletteSearchGroups,
  paletteSessionsNeedWordContent,
  paletteSessionsSearchContent,
  type PaletteFilterSuggestion,
} from "../lib/palette-sessions-search";
import type { PaletteViewContent } from "../lib/palette-view-registry";
import { useAttentionJump } from "./use-attention-jump";
import type { OsPaletteSessionsField } from "./use-os-palette-sessions-field";
import { useOsPaletteSessionsSuggestions } from "./use-os-palette-sessions-suggestions";

/** What the preview shows for one row. */
export interface PaletteSessionPreviewSource {
  readonly result: PaletteSearchResult;
  /** The words to mark in the conversation. */
  readonly words: string;
  /** The only author whose messages match. `null`: everybody. */
  readonly from: ReturnType<typeof searchFilterAuthor>;
}

export interface OsPaletteSessionsViewModel {
  readonly content: PaletteViewContent;
  /** The filters of the field, with the values that they can take. */
  readonly filters: SessionSearchFilterProps;
  /** The rows are values of a filter, not sessions. */
  readonly suggestions: readonly PaletteFilterSuggestion[];
  readonly previews: ReadonlyMap<string, PaletteSessionPreviewSource>;
  /** The project or the computer of a session. The preview names it in every scope. */
  placeOf(result: PaletteSearchResult): string;
  /** Opens a session, at the match that the preview is on. */
  openAt(source: PaletteSessionPreviewSource, preview: SessionSearchPreviewModel): void;
}

/** The text that the rows on screen answer. It is an earlier one while a new answer comes. */
function useAnsweredText(text: string, { pending, stale }: SessionSearchResults): string {
  const live = !pending && !stale;
  const [answered, setAnswered] = useState(text);
  if (live && answered !== text) setAnswered(text);
  return live ? text : answered;
}

/** Without a text there is nothing to widen: the view reads the scope that the palette opened on. */
function searchScope(
  { query, searchAllProjects }: Pick<OsPaletteSessionsField, "query" | "searchAllProjects">,
  dataScope: DataScope | null
): DataScope | null {
  return query !== "" && searchAllProjects && dataScope !== null ? { kind: "all" } : dataScope;
}

/** Closes the palette and lands on the session of a row. */
function useOpenResult(onDismiss: () => void) {
  const jumpToSession = useAttentionJump();
  return ({ sessionId, agentName, workspaceId, computerId, find }: PaletteSearchResult) => {
    onDismiss();
    jumpToSession({
      sessionId,
      agentName,
      // Absent or empty is a User session.
      workspaceId,
      ...(computerId ? { computerId } : {}),
      ...(find ? { find } : {}),
    });
  };
}

function placeOfResult(
  { view, workspaceId }: PaletteSearchResult,
  { locale, workspaces }: Pick<ProjectPaletteSessionsOptions, "locale" | "workspaces">
): string {
  if (view.place) return view.place;
  if (workspaceId === "") return destinationCopy(locale).user;
  return workspaces.find(workspace => workspace.id === workspaceId)?.name ?? workspaceId;
}

/** The scope of the operator, how it names its sessions, and where a text goes. */
function useSessionsReach(field: OsPaletteSessionsField, locale: Locale) {
  const profile = useProfileReadScope();
  const { registeredWorkspaces, dataScope } = useActiveWorkspace();
  const agentLabelOf = useSessionAgentLabelOf();
  // Breadth is the topbar globe's: a project, User (`@user`), or All projects.
  const scope = searchScope(field, dataScope);
  const linked = useLinkedSearchScope({ scope, workspaces: registeredWorkspaces });
  const naming: Omit<ProjectPaletteSessionsOptions, "query"> = {
    agentLabelOf,
    dataScope: scope,
    locale,
    ownerOf: profile.aggregate ? profile.ownerOf : undefined,
    workspaces: registeredWorkspaces,
  };
  return {
    dataScope,
    linked,
    naming,
    scope,
    reach: {
      local: scope === null ? null : sessionCatalogScopedFilters(scope, {}, profile.params),
      remote: linked.remote,
    },
    workspaces: registeredWorkspaces,
  };
}

/** The answer of a search knows every name. Until it comes, the check of this side stands. */
function filterStatuses(
  text: string,
  { query }: Pick<SessionSearchResults, "query">,
  checks: SessionSearchFilterProps["statuses"]
): SessionSearchFilterProps["statuses"] {
  return text === "" || query.filters.length === 0 ? checks : query.filters;
}

/** The sessions of the scope while there is no search, by state and with the archive. */
function useSessionsBrowse(dataScope: DataScope | null, enabled: boolean) {
  const [filterId, setFilterId] = useState<PaletteSessionFilterId>("all");
  // Transient, like the sidebar's: the archive is a way of looking right now,
  // not a preference worth round-tripping through config.
  const [archived, setArchived] = useState(false);
  const catalog = useSessionCatalog(
    dataScope,
    {
      include_health: true,
      limit: 100,
      sort: "navigator",
      ...paletteSessionFilterParams(filterId),
      ...(archived ? { archive: "only" as const } : {}),
    },
    enabled,
    { facets: true }
  );
  return { archived, catalog, filterId, setArchived, setFilterId };
}

function previewSources(
  results: readonly PaletteSearchResult[],
  { text, query }: { text: string; query: SessionSearchResults["query"] | null }
): Map<string, PaletteSessionPreviewSource> {
  const words = query === null ? "" : sessionSearchFindText(text, query);
  const from = query === null ? null : searchFilterAuthor(query.filters);
  return new Map(results.map(result => [paletteSessionRowValue(result), { result, words, from }]));
}

/**
 * The result with the match that the preview is on. A title row opens its own session: a match of a
 * child opens the child only after the operator goes to it.
 */
function atPreviewedMatch(
  { result, words }: PaletteSessionPreviewSource,
  { sequence, stepped }: Pick<SessionSearchPreviewModel, "sequence" | "stepped">
): PaletteSearchResult {
  const { match, sessionId, agentName } = result;
  if (sequence === null) return result;
  const find = { text: words, sequence };
  if (match === undefined || match.sessionId === sessionId) return { ...result, find };
  if (!stepped) return result;
  return { ...result, sessionId: match.sessionId, agentName: match.agentName || agentName, find };
}

/** A value of a filter shows the first session that stays with it. */
function suggestionPreviews(
  suggestions: readonly PaletteFilterSuggestion[],
  naming: Omit<ProjectPaletteSessionsOptions, "query">
): Map<string, PaletteSessionPreviewSource> {
  return new Map(
    suggestions.flatMap(({ value, text, found }) => {
      if (found === undefined) return [];
      const { titles, targets, messages } = paletteSearchGroups(found, { ...naming, query: text });
      const first = [...titles, ...targets, ...messages].slice(0, 1);
      return [...previewSources(first, { text, query: found.query }).values()].map(
        source => [value, source] as const
      );
    })
  );
}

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
  field,
  onDismiss,
}: {
  field: OsPaletteSessionsField;
  /** Closes the whole palette. */
  onDismiss: () => void;
}): OsPaletteSessionsViewModel {
  const locale = useLocale();
  const openResult = useOpenResult(onDismiss);
  const { dataScope, linked, naming, reach, scope, workspaces } = useSessionsReach(field, locale);
  const { before, checks, sources, suggestions } = useOsPaletteSessionsSuggestions({
    field,
    linked,
    locale,
    reach,
    scope,
    workspaces,
  });
  // The results under the values stay the ones of the other words, so an accepted value changes
  // rows that are there already.
  const asked = before === null ? field.query : sessionSearchText(field.chips, before);
  const wanted = canSearchSessions(asked) ? asked : "";
  const text = useDebouncedValue(wanted);
  const browse = useSessionsBrowse(dataScope, text === "");
  const found = useSessionSearch({ ...reach, text });
  // No result is not final while a linked computer can still have the project.
  const search = linked.waiting ? { ...found, settled: false } : found;
  const answered = useAnsweredText(text, search);

  const projection: ProjectPaletteSessionsOptions = { ...naming, query: answered };
  const rows = {
    filterId: browse.filterId,
    locale,
    openResult,
    projection,
    scopeKey: scope?.kind === "all" ? "all-workspaces" : "workspace",
    setFilterId: browse.setFilterId,
    waiting: text !== wanted,
  };
  const clearFilters = () => field.setChips([]);
  const shown = (): Pick<OsPaletteSessionsViewModel, "content" | "previews"> => {
    if (before !== null) {
      return {
        content: paletteFilterSuggestionsContent(suggestions, field.accept, locale),
        previews: suggestionPreviews(suggestions, naming),
      };
    }
    if (asked !== wanted) {
      return {
        content: paletteSessionsNeedWordContent(locale, checks, clearFilters),
        previews: new Map(),
      };
    }
    if (text === "") {
      const results = projectPaletteListResults(browse.catalog.sessions, projection);
      return {
        content: paletteSessionsBrowseContent({ ...rows, ...browse, results }),
        previews: previewSources(results, { text, query: null }),
      };
    }
    const groups = paletteSearchGroups(search, projection);
    return {
      content: paletteSessionsSearchContent({
        ...rows,
        groups,
        onClearFilters: field.chips.length > 0 ? clearFilters : undefined,
        search,
      }),
      previews: previewSources([...groups.titles, ...groups.targets, ...groups.messages], {
        text: answered,
        query: search.query,
      }),
    };
  };

  return {
    ...shown(),
    filters: {
      ...sources,
      chips: field.chips,
      onChange: field.setChips,
      statuses: filterStatuses(text, search, checks),
    },
    suggestions,
    placeOf: result => placeOfResult(result, naming),
    openAt: (source, preview) => openResult(atPreviewedMatch(source, preview)),
  };
}
