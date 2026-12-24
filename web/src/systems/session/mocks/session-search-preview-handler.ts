import { delay, HttpResponse } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";

import { searchWords } from "../lib/session-search-text";
import type {
  SessionSearchPreviewMessage,
  SessionSearchPreviewRequest,
  SessionSearchPreviewResponse,
} from "../types";
import type { SearchableMessage, SearchableSession } from "./session-search-fixtures";
import { searchFixtureHasWords, searchFixtureSegments } from "./session-search-handlers";

const PREVIEW_MESSAGES = 5;
const PREVIEW_MATCHES = 50;

type PreviewAuthor = NonNullable<SessionSearchPreviewRequest["from"]>[number];
const AUTHORS: Readonly<Record<PreviewAuthor, SearchableMessage["author"]>> = {
  me: "operator",
  agent: "agent",
};

/** The messages of one session. A child holds the messages that its parent's row quotes. */
function conversationOf(
  sessions: readonly SearchableSession[],
  sessionId: string
): readonly SearchableMessage[] {
  const own = sessions.find(({ session }) => session.id === sessionId);
  const messages = own
    ? own.messages.filter(message => message.child === undefined)
    : sessions.flatMap(entry => entry.messages.filter(({ child }) => child?.id === sessionId));
  return [...messages].sort((left, right) => left.sequence - right.sequence);
}

/** The messages around the selected one. Each side gives its free places to the other. */
function around(messages: readonly SearchableMessage[], sequence: number | null) {
  if (sequence === null) return messages.slice(-PREVIEW_MESSAGES);
  const before = messages.filter(message => message.sequence < sequence);
  const selected = messages.filter(message => message.sequence === sequence);
  const after = messages.filter(message => message.sequence > sequence);
  const others = PREVIEW_MESSAGES - selected.length;
  const next = Math.min(after.length, Math.max(Math.floor(others / 2), others - before.length));
  const previous = Math.min(before.length, others - next);
  return [...before.slice(before.length - previous), ...selected, ...after.slice(0, next)];
}

/** At most 50 matches around the selected message, and the number of matches before them. */
function matchesAround(matches: readonly SearchableMessage[], sequence: number | null) {
  const center = sequence ?? 0;
  const passed = matches.filter(match => match.sequence < center).length;
  const after = Math.min(
    matches.length - passed,
    Math.max(PREVIEW_MATCHES / 2, PREVIEW_MATCHES - passed)
  );
  const offset = Math.max(0, passed - (PREVIEW_MATCHES - after));
  return { offset, window: matches.slice(offset, passed + after) };
}

export interface SearchFixturePreviewRequest {
  readonly sessionId: string;
  readonly sequence: number | null;
  readonly text: string;
  /** Only the matches of these authors. Empty: everybody. */
  readonly from?: readonly PreviewAuthor[];
}

/** The part of a conversation that the daemon sends for one result. */
export function searchFixturePreview(
  sessions: readonly SearchableSession[],
  { sessionId, sequence, text, from = [] }: SearchFixturePreviewRequest
): SessionSearchPreviewResponse {
  const words = searchWords(text);
  const messages = conversationOf(sessions, sessionId);
  const row = (message: SearchableMessage): SessionSearchPreviewMessage => ({
    sequence: message.sequence,
    author: message.author,
    at: message.at,
    sender_title: message.senderTitle,
    selected: message.sequence === sequence,
    segments: searchFixtureSegments(message.text, words),
  });
  const matches = messages.filter(
    message =>
      (from.length === 0 || from.some(author => message.author === AUTHORS[author])) &&
      searchFixtureHasWords(message.text, words)
  );
  const { offset, window } = matchesAround(matches, sequence);
  return {
    session_id: sessionId,
    messages: around(messages, sequence).map(row),
    matches: window.map(row),
    match_offset: offset,
    match_count: matches.length,
  };
}

interface SessionSearchPreviewHandlerOptions {
  readonly sessions?: readonly SearchableSession[];
  /** The message left the session after the search found it. */
  readonly gone?: boolean;
  /** The answer never comes. */
  readonly loading?: boolean;
}

export function sessionSearchPreviewHandler({
  sessions = [],
  gone = false,
  loading = false,
}: SessionSearchPreviewHandlerOptions = {}) {
  return compozyApiMock.get("/api/sessions/search/preview", async ({ request }) => {
    if (loading) await delay("infinite");
    if (gone) {
      return HttpResponse.json(
        { error: "The message is not in the session.", code: "session_search_match_gone" },
        { status: 409 }
      );
    }
    const params = new URL(request.url).searchParams;
    const sequence = params.get("sequence");
    return HttpResponse.json(
      searchFixturePreview(sessions, {
        sessionId: params.get("session_id") ?? "",
        sequence: sequence === null ? null : Number(sequence),
        text: params.get("q") ?? "",
        from: params.getAll("from") as PreviewAuthor[],
      })
    );
  });
}
