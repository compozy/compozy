import type { SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";

import type { ProfileOwner } from "@/systems/profiles";

import type {
  SessionSearchComputer,
  SessionSearchMessageRow,
  SessionSearchResults,
  SessionSearchSessionRow,
  SessionSearchTargetRow,
} from "../hooks/use-session-search";
import type { SessionListTarget, SessionPayload } from "../types";
import type { SessionFindTarget } from "./session-deeplink-search";
import type { SessionListShelf } from "./session-list-shelf";
import { sessionRowKey } from "./session-row-ref";
import type { SessionSearchAnswer } from "./session-search-options";
import {
  sessionSearchDestination,
  sessionSearchMessageView,
  sessionSearchTargetView,
  sessionSearchTitleView,
  type SessionSearchResultView,
  type SessionSearchRowContext,
} from "./session-search-row";

/**
 * The search answer a shelf can show. The search route takes no pin filter, so on the Pinned shelf
 * only the hits whose session is pinned stay: an unpinned session never lists there. Every other
 * shelf's population is in the search request itself, so its answer stays as it is.
 */
export function sessionSearchOnShelf<
  R extends Pick<SessionSearchResults, "sessions" | "messages" | "targets">,
>(search: R, shelf: SessionListShelf): R {
  if (shelf !== "pinned") return search;
  const pinned = (row: { session: SessionPayload }) => Boolean(row.session.pinned_at);
  return {
    ...search,
    sessions: search.sessions.filter(pinned),
    messages: search.messages.filter(pinned),
    targets: search.targets.filter(pinned),
  };
}

/** One row of the message search in a list, with what its click opens. */
export interface SessionListSearchRow {
  readonly key: string;
  readonly view: SessionSearchResultView;
  readonly target: SessionListTarget;
  /** The message or the use to open at. Absent on a row that matched by its title. */
  readonly find?: SessionFindTarget;
}

export interface SessionListRowNames {
  readonly locale: Locale;
  readonly agentLabelOf: SessionAgentLabelOf;
  /** The place of a row: its project or its computer. Absent while every row has the same one. */
  readonly placeOf: (
    session: SessionPayload,
    computer: SessionSearchComputer | undefined
  ) => string | undefined;
  readonly ownerOf?: (session: SessionPayload) => ProfileOwner;
}

type FoundRow = Pick<SessionSearchSessionRow, "session" | "computer">;

function rowContext({ session, computer }: FoundRow, names: SessionListRowNames) {
  // The agents and the profiles that this page can name are the ones of this computer.
  const known = computer
    ? {}
    : { agentLabelOf: names.agentLabelOf, owner: names.ownerOf?.(session) };
  const context: SessionSearchRowContext = {
    locale: names.locale,
    place: names.placeOf(session, computer),
    ...known,
  };
  return context;
}

function rowTarget(
  { session, computer }: FoundRow,
  sessionId: string,
  agentName: string | null | undefined
): SessionListTarget {
  return {
    id: sessionId,
    agent_name: agentName?.trim() || session.agent_name,
    workspace_id: session.workspace_id,
    ...(computer ? { computerId: computer.id } : {}),
  };
}

function rowKey({ session, computer }: FoundRow): string {
  return sessionRowKey({ sessionId: session.id, computerId: computer?.id });
}

/** A row that opens the session of its match, which can be a child, at that place. */
function atMatch(
  row: SessionSearchMessageRow | SessionSearchTargetRow,
  text: string,
  query: SessionSearchAnswer["query"]
): Omit<SessionListSearchRow, "view"> {
  const { sessionId, agentName, find } = sessionSearchDestination(row, text, query);
  return { key: rowKey(row), target: rowTarget(row, sessionId, agentName), find };
}

/**
 * The sessions where only the messages have the text. The daemon leaves out the title matches that
 * it sends, and it sends a limited number. The list can load more of them, so a session that has a
 * row on screen (`shown`, by `sessionRowKey`) stays out here too.
 */
export function sessionListMessageRows(
  { messages, query }: Pick<SessionSearchResults, "messages" | "query">,
  text: string,
  names: SessionListRowNames,
  shown: ReadonlySet<string>
): SessionListSearchRow[] {
  const kept = messages.filter(row => !shown.has(rowKey(row)));
  return kept.map(row => ({
    view: sessionSearchMessageView(row, rowContext(row, names)),
    ...atMatch(row, text, query),
  }));
}

/** The sessions that used the file or the command of a filter. Each one opens at its last use. */
export function sessionListTargetRows(
  { targets, query }: Pick<SessionSearchResults, "targets" | "query">,
  text: string,
  names: SessionListRowNames
): SessionListSearchRow[] {
  return targets.map(row => ({
    view: sessionSearchTargetView(row, query, rowContext(row, names)),
    ...atMatch(row, text, query),
  }));
}

/**
 * The title matches of a text with filter words, such as `project:compozy`. The groups of the list
 * read these words as plain text and find nothing, so the search gives the rows. Without a filter
 * word, the groups have them all.
 */
export function sessionListFilteredTitleRows(
  results: Pick<SessionSearchResults, "sessions" | "query">,
  names: SessionListRowNames
): SessionListSearchRow[] {
  if (results.query.filters.length === 0) return [];
  return results.sessions.map(row => ({
    key: rowKey(row),
    view: sessionSearchTitleView(row, rowContext(row, names)),
    target: rowTarget(row, row.session.id, row.session.agent_name),
  }));
}

/** Says why a filter word gave no result. An applied filter has nothing to say. */
export function sessionSearchFilterProblem(
  { key, value, status }: SessionSearchAnswer["query"]["filters"][number],
  locale: Locale
): string | null {
  if (status === "applied") return null;
  if (status === "unknown_value" && key === "project") {
    return m.session_list_search_no_project_named({ name: value }, { locale });
  }
  if (status === "unknown_value" && key === "agent") {
    return m.session_list_search_no_agent_named({ name: value }, { locale });
  }
  if (key === "before" || key === "after") {
    return m.session_list_search_invalid_date({ filter: key, value }, { locale });
  }
  if (key === "from") return m.session_list_search_invalid_author({ value }, { locale });
  if (key === "is") return m.session_list_search_invalid_shelf({ value }, { locale });
  return m.session_list_search_invalid_filter({ filter: key, value }, { locale });
}
