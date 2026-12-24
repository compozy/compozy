import type { Locale } from "@compozy/i18n";
import * as list from "@compozy/i18n/messages/session_list";
import { useLocale } from "@compozy/i18n/react";

import { useMediaQuery } from "@/hooks/use-media-query";
import { useProfileReadScope } from "@/systems/profiles";
import {
  sessionCatalogScopedFilters,
  useLinkedSearchScope,
  useRemoteSessionsFanout,
  useSessionAgentLabelOf,
  useSessionCatalog,
  useSessionSearch,
  type SessionPayload,
  type SessionSearchIndexSummary,
  type SessionSearchResults,
} from "@/systems/session";
import type { DataScope, WorkspacePayload } from "@/systems/workspace";

import type { CmdPaletteRankSignals } from "../lib/cmd-palette-types";
import { paletteSessionSearchEnabled } from "../lib/palette-entity-query";
import { mergeRemotePaletteSessions } from "../lib/palette-remote-sessions";
import {
  projectPaletteMessageResults,
  projectPaletteSessions,
  projectPaletteTitleResults,
  type PaletteSearchResult,
  type ProjectPaletteSessionsOptions,
} from "../lib/palette-session-rows";
import type { OsPaletteSessionResult } from "./use-os-palette-entities";

const LIST_PAGE = 100;
const ROOT_SESSIONS = 3;
const ROOT_MESSAGES = 3;
/** On a low window, one row less keeps "Show all results in Sessions" in view. */
const ROOT_MESSAGES_LOW_WINDOW = 2;
const LOW_WINDOW = "(max-height: 760px)";

/** The session search that the rows on screen answer. */
export interface OsPaletteSessionSearch {
  /** The answer to this text is here, with or without rows. */
  readonly settled: boolean;
  /** The first answer is on its way, and there are no earlier rows to show. */
  readonly pending: boolean;
  /** One project was searched, so the same text can go to every project. */
  readonly canWiden: boolean;
  /** Every session that matches, also the ones that the root does not show. */
  readonly total: number;
  /** A computer had more sessions than it sent. */
  readonly truncated: boolean;
  /** Why the search does not take the text. */
  readonly filterProblems: readonly string[];
  readonly index: SessionSearchIndexSummary | null;
  readonly olderComputers: readonly string[];
  readonly incompleteComputers: SessionSearchResults["incompleteComputers"];
}

export interface OsPaletteSessionResults {
  /**
   * Absent when no text searched the sessions. A cleared field keeps it until its rows leave, so
   * an archived or a Later row never loses its mark on the way out.
   */
  readonly sessionSearch?: OsPaletteSessionSearch;
  readonly sessions: readonly OsPaletteSessionResult[];
  readonly sessionTotal: number;
  /** Sessions where only a message has the text. */
  readonly messages: readonly PaletteSearchResult[];
}

interface PaletteSessionRead extends OsPaletteSessionResults {
  /** Sessions of this computer that were read, for the names of the open tabs. */
  readonly localSessions: readonly SessionPayload[];
}

interface ReadOptions {
  readonly open: boolean;
  /** `null` while the destination is unsettled: no session read runs. */
  readonly dataScope: DataScope | null;
  readonly destination: boolean;
  readonly signals: CmdPaletteRankSignals | null;
}

export interface UseOsPaletteSessionResultsOptions extends ReadOptions {
  /** The operator sent the text in the field to every project. */
  readonly searchAllProjects: boolean;
  /** The text in the field. */
  readonly query: string;
  /** The text that the reads use, after the operator stops typing. */
  readonly settledQuery: string;
  /** The focused window's worktree. Only the list without text stays inside it. */
  readonly worktree: { readonly worktreeId?: string; readonly resolved: boolean };
  readonly workspaces: ReadonlyArray<Pick<WorkspacePayload, "id" | "name" | "repository_key">>;
}

/** Without text there is nothing to widen: the palette reads the scope it opened on. */
function paletteSearchScope(
  dataScope: DataScope | null,
  query: string,
  searchAllProjects: boolean
): DataScope | null {
  return searchAllProjects && query !== "" && dataScope !== null ? { kind: "all" } : dataScope;
}

/** Whether a text searches the sessions of this computer and of the linked ones. */
function searchesSessions(
  { open, dataScope, destination, signals }: ReadOptions,
  query: string
): boolean {
  return (
    open &&
    dataScope !== null &&
    query !== "" &&
    paletteSessionSearchEnabled(destination, query, signals)
  );
}

/**
 * The sessions of the palette. A text searches titles and messages, on a shelf or not, in any
 * worktree and on every computer. A destination without text lists the sessions it can open.
 */
export function useOsPaletteSessionResults(
  options: UseOsPaletteSessionResultsOptions
): PaletteSessionRead {
  const { dataScope, settledQuery } = options;
  const locale = useLocale();
  const profile = useProfileReadScope();
  const lowWindow = useMediaQuery(LOW_WINDOW);
  const agentLabelOf = useSessionAgentLabelOf({ enabled: options.open });
  const searching = searchesSessions(options, settledQuery);
  const scope = paletteSearchScope(dataScope, settledQuery, options.searchAllProjects);
  const { remote, waiting } = useLinkedSearchScope({
    scope,
    workspaces: options.workspaces,
    enabled: searching,
  });
  const search = useSessionSearch({
    text: searching ? settledQuery : "",
    local:
      searching && scope !== null ? sessionCatalogScopedFilters(scope, {}, profile.params) : null,
    remote,
  });
  const projection: ProjectPaletteSessionsOptions = {
    agentLabelOf,
    dataScope: scope,
    locale,
    ownerOf: profile.aggregate ? profile.ownerOf : undefined,
    query: settledQuery,
    workspaces: options.workspaces,
  };
  const listed = useListedSessions(options, scope, projection);
  return searching
    ? searchedSessions(options, search, projection, {
        linkedWaiting: waiting,
        messages: lowWindow ? ROOT_MESSAGES_LOW_WINDOW : ROOT_MESSAGES,
        widenable: scope?.kind === "project",
      })
    : listed;
}

/** The sessions that a destination can open before any text. Nothing is read in the other cases. */
function useListedSessions(
  options: UseOsPaletteSessionResultsOptions,
  scope: DataScope | null,
  projection: ProjectPaletteSessionsOptions
): PaletteSessionRead {
  const { worktree } = options;
  const listing = options.open && options.destination && options.settledQuery === "";
  const catalog = useSessionCatalog(
    scope,
    {
      limit: LIST_PAGE,
      ...(scope?.kind === "project" ? { worktree: worktree.worktreeId } : {}),
    },
    listing && worktree.resolved
  );
  const linked = useRemoteSessionsFanout({ enabled: listing && options.dataScope !== null });
  const rows = listing
    ? mergeRemotePaletteSessions(
        projectPaletteSessions(catalog.sessions, projection),
        linked.remoteSessions,
        projection.locale
      )
    : [];
  return {
    ...(isStarting(options) ? { sessionSearch: STARTING_SEARCH } : {}),
    sessions: withBusy(rows, isWaiting(options) || catalog.paging),
    sessionTotal: rows.length,
    messages: [],
    localSessions: listing ? catalog.sessions : [],
  };
}

/** The field has a newer text than the reads. */
function isWaiting({
  query,
  settledQuery,
}: Pick<UseOsPaletteSessionResultsOptions, "query" | "settledQuery">): boolean {
  return settledQuery !== query.trim();
}

/** The first text is in the field, and its search starts when the operator stops typing. */
function isStarting(options: UseOsPaletteSessionResultsOptions): boolean {
  const { destination, query } = options;
  return isWaiting(options) && !destination && searchesSessions(options, query.trim());
}

function searchedSessions(
  options: UseOsPaletteSessionResultsOptions,
  search: SessionSearchResults,
  projection: ProjectPaletteSessionsOptions,
  {
    linkedWaiting,
    messages: messageLimit,
    widenable,
  }: { linkedWaiting: boolean; messages: number; widenable: boolean }
): PaletteSessionRead {
  const { destination, query, signals } = options;
  const waiting = isWaiting(options);
  const busy = waiting || search.stale;
  const titles = projectPaletteTitleResults(search, projection);
  // A destination takes a session, not a place in its conversation.
  const messages = destination ? [] : projectPaletteMessageResults(search, projection);
  const titleLimit = destination ? signals?.weights.entity_section_visible_cap : ROOT_SESSIONS;
  // The root has no group for a file or a command. The Sessions view shows them.
  const total = titles.length + messages.length + search.targets.length;
  const typing = waiting && query.trim() !== "";
  const pending = search.pending || (typing && total === 0);
  return {
    sessionSearch: {
      settled: !waiting && !linkedWaiting && search.settled,
      pending,
      // Offered with the first answer, so that Enter on a fast query never widens it.
      canWiden: widenable && query.trim() !== "" && !destination && !pending,
      total,
      truncated: search.truncated,
      ...searchLacks(search, projection.locale),
      olderComputers: search.olderComputers,
      incompleteComputers: search.incompleteComputers,
    },
    sessions: withBusy(titles.slice(0, titleLimit), busy),
    sessionTotal: titles.length,
    messages: withBusy(messages.slice(0, messageLimit), busy),
    localSessions: sessionsOfThisComputer(search),
  };
}

/** A refused text says nothing about the index, so only the refusal shows. */
function searchLacks(
  { index, refused }: Pick<SessionSearchResults, "index" | "refused">,
  locale: Locale
): Pick<OsPaletteSessionSearch, "filterProblems" | "index"> {
  return refused
    ? { filterProblems: [list.session_list_search_refused({}, { locale })], index: null }
    : { filterProblems: [], index };
}

/** The text is new and its read did not start yet. */
const STARTING_SEARCH: OsPaletteSessionSearch = {
  settled: false,
  pending: true,
  canWiden: false,
  total: 0,
  truncated: false,
  filterProblems: [],
  index: null,
  olderComputers: [],
  incompleteComputers: [],
};

/** Rows of an earlier answer stay on screen, and nothing opens from them. */
function withBusy<T extends OsPaletteSessionResult>(rows: readonly T[], busy: boolean): T[] {
  return rows.map(row => ({ ...row, busy }));
}

function sessionsOfThisComputer({
  sessions,
  messages,
}: Pick<SessionSearchResults, "sessions" | "messages">): SessionPayload[] {
  return [...sessions, ...messages].flatMap(row => (row.computer ? [] : [row.session]));
}
