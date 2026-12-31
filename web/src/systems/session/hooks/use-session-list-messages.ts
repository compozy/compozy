import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { useLocale } from "@compozy/i18n/react";

import { computerWorkspaceBadgeIdentity } from "../lib/session-list-computer-filter";
import { remoteMessageScopes } from "../lib/session-list-message-scopes";
import {
  sessionListFilteredTitleRows,
  sessionListMessageRows,
  sessionListTargetRows,
  sessionSearchFilterProblem,
  sessionSearchOnShelf,
  type SessionListRowNames,
  type SessionListSearchRow,
} from "../lib/session-list-messages";
import { firstFilterProblem, sessionListFilterNames } from "../lib/session-list-wordless-search";
import { canSearchSessions } from "../lib/session-search-query";
import type { SessionSearchIndexSummary } from "../types";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";
import { useSessionAgentLabelOf } from "./use-session-display-title";
import type { useSessionListComputers } from "./use-session-list-computers";
import { useSessionListAgentOptions } from "./use-session-list-filter-sources";
import type { SessionListViewModel } from "./session-list-view-types";
import { useSessionListShownRowKeys } from "./use-session-list-shown-rows";
import { useSessionSearch, type SessionSearchResults } from "./use-session-search";

/**
 * What the search adds to the titles of the list. `off`: nothing is searched. `searching`: no row
 * yet, and an answer can still bring one. `none`: every answer is here, and there is no row.
 * `refused`: the search does not take the text, so nothing can say that no session has it.
 */
export type SessionListMessageStatus = "off" | "searching" | "found" | "none" | "refused";

export interface SessionListMessages {
  readonly status: SessionListMessageStatus;
  /** Title matches that the groups of the list cannot read, because the text has filter words. */
  readonly titles: readonly SessionListSearchRow[];
  /** Sessions that used the file or the command of a filter, the best first. */
  readonly targets: readonly SessionListSearchRow[];
  /** Sessions where only a message has the text, the best first. */
  readonly messages: readonly SessionListSearchRow[];
  /** For each group, a computer had more rows than it sent. */
  readonly truncatedGroups: SessionSearchResults["truncatedGroups"];
  /** The rows still answer an earlier text, so nothing opens from them. */
  readonly busy: boolean;
  /** Every result of the text, after the answers settle. `null` before that. */
  readonly settledCount: number | null;
  readonly index: SessionSearchIndexSummary | null;
  readonly olderComputers: readonly string[];
  readonly incompleteComputers: SessionSearchResults["incompleteComputers"];
  /**
   * A group of the answer has more rows, or the search did not read everything for it. The titles
   * are in `settledCount` with and without a filter, so a cut there counts too.
   */
  readonly limited: boolean;
  /** Why a filter word of the text gave no result, or why the search does not take the text. */
  readonly filterProblems: readonly string[];
}

const OFF: SessionListMessages = {
  status: "off",
  titles: [],
  targets: [],
  messages: [],
  truncatedGroups: { sessions: false, messages: false, targets: false },
  busy: false,
  settledCount: null,
  index: null,
  olderComputers: [],
  incompleteComputers: [],
  limited: false,
  filterProblems: [],
};

const NO_COMPUTERS: ReturnType<typeof remoteMessageScopes> = new Map();

type Computers = ReturnType<typeof useSessionListComputers>;

/**
 * The computers that the list shows now, without this one. A computer the Always-on shelf leaves
 * out is not searched either: it never gets a read for that shelf (US-002 EC-2).
 */
function listedComputers(multi: Computers | null): readonly ComputerSessionsSource[] {
  if (multi === null) return [];
  const scoped = multi.scopedRemoteSource;
  if (scoped) return multi.alwaysOnOmitted.some(item => item.id === scoped.key) ? [] : [scoped];
  return multi.multiComputerVisible ? multi.computerSources.sources : [];
}

/** All projects names the project of each row. A list of several computers names the computer. */
function placeReader(
  view: SessionListViewModel,
  scoped: ComputerSessionsSource | null,
  locale: Locale
): SessionListRowNames["placeOf"] {
  const names = new Map(scoped?.workspaces.map(({ id, name }) => [id, name] as const));
  return (session, computer) => {
    if (computer === undefined) return view.badgeOf?.(session).name;
    if (scoped === null) {
      return computer.offline
        ? m.session_list_search_offline_computer({ computer: computer.name }, { locale })
        : computer.name;
    }
    if (!view.allProjects) return undefined;
    return computerWorkspaceBadgeIdentity(session.workspace_id, names, locale, { isRemote: true })
      .name;
  };
}

function messageStatus(
  search: SessionSearchResults,
  rows: number,
  waiting: boolean
): SessionListMessageStatus {
  if (rows > 0) return "found";
  if (waiting) return "searching";
  if (search.refused) return "refused";
  return search.settled || search.failed ? "none" : "searching";
}

/** What the list asks the search: its settled text, on this computer or on the other ones. */
function listSearch(view: SessionListViewModel, multi: Computers | null) {
  const text = view.messageScopes ? (view.groupFilters.q?.trim() ?? "") : "";
  const scoped = multi?.scopedRemoteSource ?? null;
  const listed = listedComputers(multi);
  return {
    text,
    scoped,
    listed,
    local: scoped === null ? (view.messageScopes ?? []) : [],
    remote:
      text === "" ? NO_COMPUTERS : remoteMessageScopes(listed, multi?.dataScope ?? null, view),
  };
}

function filterProblems({ query, refused }: SessionSearchResults, locale: Locale): string[] {
  if (refused) return [m.session_list_search_refused({}, { locale })];
  return query.filters.flatMap(filter => sessionSearchFilterProblem(filter, locale) ?? []);
}

/** A text without a word, a file or a command. The search refuses it, so the list answers itself. */
function wordlessMessages(
  text: string,
  problem: string | null,
  locale: Locale
): SessionListMessages {
  if (problem !== null) return { ...OFF, status: "none", filterProblems: [problem] };
  // The field already has another text, and that one settles next.
  if (text.trim() === "" || canSearchSessions(text)) return { ...OFF, status: "searching" };
  return {
    ...OFF,
    status: "refused",
    filterProblems: [m.session_list_search_add_a_word({}, { locale })],
  };
}

/**
 * Searches the messages of the sessions that the list shows: the same computers, the same shelf and
 * the same filters, in any worktree. `text` is the text in the field, before it settles.
 */
export function useSessionListMessages(
  view: SessionListViewModel,
  multi: Computers | null,
  text: string
): SessionListMessages {
  const locale = useLocale();
  const agentLabelOf = useSessionAgentLabelOf();
  const agents = useSessionListAgentOptions();
  const { text: settledText, scoped, listed, local, remote } = listSearch(view, multi);
  const searchable = canSearchSessions(settledText);
  const search = sessionSearchOnShelf(
    useSessionSearch({
      text: searchable ? settledText : "",
      local,
      remote: remote.size > 0 ? computer => remote.get(computer.id) ?? null : null,
    }),
    view.shelf
  );
  // The groups of the list read a filter word as plain text, so then the answer alone decides.
  const shown = useSessionListShownRowKeys(
    search.messages.length > 0 && search.query.filters.length === 0
  );
  // A label filter can leave no session to search, and then the titles decide alone.
  if (settledText === "" || local.length + remote.size === 0) return OFF;
  if (!searchable) {
    const known = sessionListFilterNames({ view, local, remote, listed }, agents);
    return wordlessMessages(text, firstFilterProblem(text, known, agents, locale), locale);
  }

  const names: SessionListRowNames = {
    locale,
    agentLabelOf,
    placeOf: placeReader(view, scoped, locale),
    ...(view.aggregate ? { ownerOf: view.ownerOf } : {}),
  };
  const titles = sessionListFilteredTitleRows(search, names);
  const targets = sessionListTargetRows(search, settledText, names);
  const messages = sessionListMessageRows(search, settledText, names, shown);
  const matches = targets.length + messages.length;
  const waiting = text.trim() !== settledText;
  const status = messageStatus(search, titles.length + matches, waiting);
  return {
    status,
    titles,
    targets,
    messages,
    truncatedGroups: search.truncatedGroups,
    busy: waiting || search.stale,
    settledCount: !waiting && search.settled ? search.sessions.length + matches : null,
    index: search.refused ? null : search.index,
    olderComputers: search.olderComputers,
    incompleteComputers: search.incompleteComputers,
    limited: search.truncated,
    filterProblems: filterProblems(search, locale),
  };
}
