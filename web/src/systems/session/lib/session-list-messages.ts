import type { SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";

import type { ProfileOwner } from "@/systems/profiles";

import type {
  SessionSearchComputer,
  SessionSearchMessageRow,
  SessionSearchResults,
  SessionSearchSessionRow,
} from "../hooks/use-session-search";
import type { SessionListTarget, SessionPayload } from "../types";
import type { SessionFindTarget } from "./session-deeplink-search";
import { getSessionDisplayTitle } from "./session-display-title";
import { caseFoldForSearch } from "./session-find-text";
import { sessionRowKey } from "./session-row-ref";
import type { SessionSearchAnswer } from "./session-search-options";
import {
  sessionSearchDestination,
  sessionSearchMessageView,
  sessionSearchTitleView,
  type SessionSearchResultView,
  type SessionSearchRowContext,
} from "./session-search-row";

/** One row of the message search in a list, with what its click opens. */
export interface SessionListSearchRow {
  readonly key: string;
  readonly view: SessionSearchResultView;
  readonly target: SessionListTarget;
  /** The message to open at. Absent on a row that matched by its title. */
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

/** The search reads a text without case or accents: "sessao" finds "Sessão". */
function searchKey(text: string): string {
  return caseFoldForSearch(text.normalize("NFD").replace(/\p{M}/gu, "")).folded;
}

/** Whether the list finds the session by its title, its agent or its branch, as the daemon does. */
function isTitleMatch(
  { session }: FoundRow,
  terms: SessionSearchAnswer["query"]["terms"],
  locale: Locale
): boolean {
  const fields = [
    getSessionDisplayTitle(session, undefined, locale),
    session.agent_name ?? "",
    session.branch ?? "",
  ].map(searchKey);
  return (
    terms.length > 0 &&
    terms.every(({ text }) => fields.some(field => field.includes(searchKey(text))))
  );
}

/**
 * The sessions where only the messages have the text. The daemon leaves out the title matches that
 * it sends, and it sends a limited number: with more of them, a session that a group of the list
 * shows can come here too, and it stays out.
 */
export function sessionListMessageRows(
  results: Pick<SessionSearchResults, "messages" | "query" | "truncated">,
  text: string,
  names: SessionListRowNames
): SessionListSearchRow[] {
  const { messages, query, truncated } = results;
  const kept = truncated
    ? messages.filter(row => !isTitleMatch(row, query.terms, names.locale))
    : messages;
  return kept.map((row: SessionSearchMessageRow) => {
    const destination = sessionSearchDestination(row, text, query);
    return {
      key: rowKey(row),
      view: sessionSearchMessageView(row, rowContext(row, names)),
      target: rowTarget(row, destination.sessionId, destination.agentName),
      find: destination.find,
    };
  });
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
