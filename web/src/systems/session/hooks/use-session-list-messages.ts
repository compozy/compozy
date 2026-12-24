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
  type SessionListRowNames,
  type SessionListSearchRow,
} from "../lib/session-list-messages";
import type { SessionSearchIndexSummary } from "../types";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";
import { useSessionAgentLabelOf } from "./use-session-display-title";
import type { useSessionListComputers } from "./use-session-list-computers";
import type { SessionListViewModel } from "./session-list-view-types";
import { useSessionListShownRowKeys } from "./use-session-list-shown-rows";
import { useSessionSearch, type SessionSearchResults } from "./use-session-search";

/**
 * What the search adds to the titles of the list. `off`: nothing is searched. `searching`: no row
 * yet, and an answer can still bring one. `none`: every answer is here, and there is no row.
 */
export type SessionListMessageStatus = "off" | "searching" | "found" | "none";

export interface SessionListMessages {
  readonly status: SessionListMessageStatus;
  /** Title matches that the groups of the list cannot read, because the text has filter words. */
  readonly titles: readonly SessionListSearchRow[];
  /** Sessions that used the file or the command of a filter, the best first. */
  readonly targets: readonly SessionListSearchRow[];
  /** Sessions where only a message has the text, the best first. */
  readonly messages: readonly SessionListSearchRow[];
  /** A computer had more rows than it sent. */
  readonly truncated: boolean;
  /** The rows still answer an earlier text, so nothing opens from them. */
  readonly busy: boolean;
  /** Every result of the text, after the answers settle. `null` before that. */
  readonly settledCount: number | null;
  readonly index: SessionSearchIndexSummary | null;
  readonly olderComputers: readonly string[];
  readonly incompleteComputers: SessionSearchResults["incompleteComputers"];
  /** A group that the search gives has more rows, or the search did not read everything for it. */
  readonly limited: boolean;
  /** Why a filter word of the text gave no result. */
  readonly filterProblems: readonly string[];
}

const OFF: SessionListMessages = {
  status: "off",
  titles: [],
  targets: [],
  messages: [],
  truncated: false,
  busy: false,
  settledCount: null,
  index: null,
  olderComputers: [],
  incompleteComputers: [],
  limited: false,
  filterProblems: [],
};

/** The search did not answer, so the list has its title matches alone. */
const NO_ANSWER: SessionSearchIndexSummary = {
  state: "unavailable",
  indexed_sessions: 0,
  total_sessions: 0,
};

const NO_COMPUTERS: ReturnType<typeof remoteMessageScopes> = new Map();

type Computers = ReturnType<typeof useSessionListComputers>;

/** The computers that the list shows now, without this one. */
function listedComputers(multi: Computers | null): readonly ComputerSessionsSource[] {
  if (multi === null) return [];
  if (multi.scopedRemoteSource) return [multi.scopedRemoteSource];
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
  return !waiting && (search.settled || search.failed) ? "none" : "searching";
}

/** What the list asks the search: its settled text, on this computer or on the other ones. */
function listSearch(view: SessionListViewModel, multi: Computers | null) {
  const text = view.messageScopes ? (view.groupFilters.q?.trim() ?? "") : "";
  const scoped = multi?.scopedRemoteSource ?? null;
  return {
    text,
    scoped,
    local: scoped === null ? (view.messageScopes ?? []) : [],
    remote:
      text === ""
        ? NO_COMPUTERS
        : remoteMessageScopes(listedComputers(multi), multi?.dataScope ?? null, view),
  };
}

function filterProblems({ query }: SessionSearchResults, locale: Locale): string[] {
  return query.filters.flatMap(filter => sessionSearchFilterProblem(filter, locale) ?? []);
}

/** Without a filter, the groups of the list have every title match, so a cut there hides nothing. */
function isLimited({ query, truncatedGroups }: SessionSearchResults): boolean {
  const { sessions, messages, targets } = truncatedGroups;
  return messages || (query.filters.length > 0 && (sessions || targets));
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
  const { text: settledText, scoped, local, remote } = listSearch(view, multi);
  const search = useSessionSearch({
    text: settledText,
    local,
    remote: remote.size > 0 ? computer => remote.get(computer.id) ?? null : null,
  });
  // The groups of the list read a filter word as plain text, so then the answer alone decides.
  const shown = useSessionListShownRowKeys(
    search.messages.length > 0 && search.query.filters.length === 0
  );
  // A label filter can leave no session to search, and then the titles decide alone.
  if (settledText === "" || local.length + remote.size === 0) return OFF;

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
    truncated: search.truncated,
    busy: waiting || search.stale,
    settledCount: !waiting && search.settled ? search.sessions.length + matches : null,
    index: search.failed ? NO_ANSWER : search.index,
    olderComputers: search.olderComputers,
    incompleteComputers: search.incompleteComputers,
    limited: isLimited(search),
    filterProblems: filterProblems(search, locale),
  };
}
