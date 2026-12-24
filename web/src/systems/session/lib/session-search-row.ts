import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import type { SessionAgentLabelOf } from "@compozy/client-core";

import type { ProfileOwner } from "@/systems/profiles";

import type {
  SessionPayload,
  SessionSearchMatch,
  SessionSearchSegment,
  SessionSearchTargetMatch,
} from "../types";
import type {
  SessionSearchMessageRow,
  SessionSearchSessionRow,
  SessionSearchTargetRow,
} from "../hooks/use-session-search";
import type { SessionFindTarget } from "./session-deeplink-search";
import { getSessionDisplayTitle } from "./session-display-title";
import type { SessionSearchAnswer } from "./session-search-options";
import { titleSegments } from "./session-search-text";

/** The shelf a session is on. The active list has no word for itself. */
export type SessionSearchShelf = "archived" | "later";

/** The sentence of a result and who wrote it. */
export interface SessionSearchSaid {
  readonly author: SessionSearchMatch["author"];
  /** The agent that wrote it: the one of the child session when the sentence is in a child. */
  readonly agentName: string;
  readonly senderTitle?: string;
  readonly childTitle?: string;
  readonly segments: readonly SessionSearchSegment[];
}

/** The file or the command that a session used. */
export interface SessionSearchUsed {
  readonly kind: SessionSearchTargetMatch["kind"];
  readonly action: SessionSearchTargetMatch["action"];
  readonly uses: number;
  /** The path or the command, with the part that the filter names. */
  readonly segments: readonly SessionSearchSegment[];
  /** The child session that used it. */
  readonly child?: { readonly title: string; readonly agentName: string };
}

/** One result as its row draws it. The palette and the session list read the same facts. */
export interface SessionSearchResultView {
  readonly title: readonly SessionSearchSegment[];
  readonly agentName: string;
  readonly badge?: SessionPayload["badge"];
  /** The child session that has the best message, when the title matched. */
  readonly matchedChild?: { readonly title: string; readonly agentName: string };
  /** The time of the message, or of the last activity when the title matched. */
  readonly at?: string;
  readonly said?: SessionSearchSaid;
  readonly used?: SessionSearchUsed;
  readonly matchCount: number;
  readonly shelf?: SessionSearchShelf;
  readonly pullRequestLabel?: string;
  /** The project or the computer. Absent while every row has the same one. */
  readonly place?: string;
  readonly owner?: ProfileOwner;
}

/** What the surface knows about a row and the search does not. */
export interface SessionSearchRowContext {
  readonly agentLabelOf?: SessionAgentLabelOf;
  readonly locale?: Locale;
  readonly place?: string;
  readonly owner?: ProfileOwner;
  readonly pullRequestLabel?: string;
}

export function sessionSearchShelf(session: SessionPayload): SessionSearchShelf | undefined {
  if (session.archived_at) return "archived";
  return session.later ? "later" : undefined;
}

export function sessionSearchShelfLabel(
  shelf: SessionSearchShelf | undefined,
  locale: Locale
): string | null {
  if (shelf === "archived") return m.session_list_archived({}, { locale });
  return shelf === "later" ? m.session_list_later({}, { locale }) : null;
}

function sessionFacts(
  row: Pick<SessionSearchSessionRow, "session" | "computer" | "match_count">,
  { place, owner, pullRequestLabel }: SessionSearchRowContext
) {
  const { session } = row;
  return {
    agentName: session.agent_name?.trim() ?? "",
    // A computer that is away cannot say what its sessions do now.
    badge: row.computer?.offline ? undefined : session.badge,
    matchCount: row.match_count,
    shelf: sessionSearchShelf(session),
    owner,
    place,
    pullRequestLabel,
  };
}

function plainTitle(
  session: SessionPayload,
  { agentLabelOf, locale = getLocale() }: SessionSearchRowContext
): SessionSearchSegment[] {
  return [{ text: getSessionDisplayTitle(session, agentLabelOf, locale) }];
}

/** A session whose title, agent, branch or pull request matches. */
export function sessionSearchTitleView(
  row: SessionSearchSessionRow,
  context: SessionSearchRowContext = {}
): SessionSearchResultView {
  const { session, child, match } = row;
  const childTitle = match?.session_title?.trim();
  return {
    ...sessionFacts(row, context),
    matchedChild: childTitle
      ? { title: childTitle, agentName: match?.agent_name?.trim() ?? "" }
      : undefined,
    title: row.title_segments.length > 0 ? row.title_segments : plainTitle(session, context),
    at: session.updated_at,
    // The title that matched is the one of a child, so the row says which.
    said: child
      ? { author: "agent", agentName: child.agent_name, segments: child.title_segments }
      : undefined,
  };
}

/** A session where only the messages match, with its best sentence. */
export function sessionSearchMessageView(
  row: SessionSearchMessageRow,
  context: SessionSearchRowContext = {}
): SessionSearchResultView {
  const { session, match } = row;
  return {
    ...sessionFacts(row, context),
    title: plainTitle(session, context),
    at: match.at,
    said: {
      author: match.author,
      agentName: match.agent_name?.trim() || (session.agent_name?.trim() ?? ""),
      senderTitle: match.sender_title?.trim() || undefined,
      childTitle: match.session_title?.trim() || undefined,
      segments: match.segments,
    },
  };
}

/** A session that used a file or a command, with its last use. */
export function sessionSearchTargetView(
  row: SessionSearchTargetRow,
  query: SessionSearchAnswer["query"],
  context: SessionSearchRowContext = {}
): SessionSearchResultView {
  const { session, match } = row;
  const key = match.kind === "file" ? "file" : "cmd";
  const named = query.filters.flatMap(filter => (filter.key === key ? [filter.value] : []));
  return {
    ...sessionFacts(row, context),
    title: plainTitle(session, context),
    at: match.at,
    used: {
      kind: match.kind,
      action: match.action,
      uses: match.uses,
      segments: titleSegments(match.target, named),
      child: match.session_title?.trim()
        ? { title: match.session_title.trim(), agentName: match.agent_name?.trim() ?? "" }
        : undefined,
    },
  };
}

/** A session that a list shows without a text. */
export function sessionSearchListView(
  session: SessionPayload,
  context: SessionSearchRowContext = {}
): SessionSearchResultView {
  return {
    ...sessionFacts({ session, match_count: 0 }, context),
    title: plainTitle(session, context),
    at: session.updated_at,
  };
}

/** The conversation that a result opens. A match in a child opens the child. */
export interface SessionSearchDestination {
  readonly sessionId: string;
  readonly agentName: string;
  readonly find: SessionFindTarget;
}

/**
 * The words that Find shows: the text as typed, or only its words when a part of it was a filter.
 * A phrase keeps its quotes, so that Find reads it as one term too.
 */
export function sessionSearchFindText(text: string, query: SessionSearchAnswer["query"]): string {
  if (query.filters.length === 0) return text.trim();
  return query.terms.map(term => (/\s/.test(term.text) ? `"${term.text}"` : term.text)).join(" ");
}

export function sessionSearchDestination(
  {
    session,
    match,
  }: {
    readonly session: SessionPayload;
    readonly match: Pick<SessionSearchMatch, "session_id" | "agent_name" | "sequence">;
  },
  text: string,
  query: SessionSearchAnswer["query"]
): SessionSearchDestination {
  return {
    sessionId: match.session_id,
    agentName: match.agent_name?.trim() || (session.agent_name?.trim() ?? ""),
    find: { text: sessionSearchFindText(text, query), sequence: match.sequence },
  };
}
